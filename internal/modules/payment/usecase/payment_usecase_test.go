package usecase_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/payment/domain"
	"ticket-booking-go/internal/modules/payment/usecase"
	"ticket-booking-go/internal/platform/paymentgw"
)

type mockPaymentRepo struct {
	bookings       map[string]*domain.BookingSnapshot
	payments       map[uuid.UUID]*domain.PaymentSnapshot
	categoryStock  map[uuid.UUID]int32
	outboxEvents   []*domain.OutboxEvent
	refundRequests []*domain.RefundRequest
	txCalls        int
}

func newMockPaymentRepo() *mockPaymentRepo {
	return &mockPaymentRepo{
		bookings:      make(map[string]*domain.BookingSnapshot),
		payments:      make(map[uuid.UUID]*domain.PaymentSnapshot),
		categoryStock: make(map[uuid.UUID]int32),
	}
}

func (m *mockPaymentRepo) ExecWebhookTx(
	ctx context.Context,
	bookingCode string,
	fn func(ctx context.Context, txStore domain.PaymentTxStore, booking *domain.BookingSnapshot, payment *domain.PaymentSnapshot) error,
) error {
	m.txCalls++
	b, ok := m.bookings[bookingCode]
	if !ok {
		return domain.ErrBookingNotFound
	}
	p, ok := m.payments[b.ID]
	if !ok {
		return domain.ErrPaymentNotFound
	}

	bCopy := *b
	pCopy := *p
	store := &mockTxStore{repo: m}
	if err := fn(ctx, store, &bCopy, &pCopy); err != nil {
		return err
	}
	return nil
}

type mockTxStore struct {
	repo *mockPaymentRepo
}

func (s *mockTxStore) UpdateBookingStatus(ctx context.Context, bookingID uuid.UUID, status domain.BookingStatus) (*domain.BookingSnapshot, error) {
	for _, b := range s.repo.bookings {
		if b.ID == bookingID {
			b.Status = status
			b.UpdatedAt = time.Now().UTC()
			copyB := *b
			return &copyB, nil
		}
	}
	return nil, domain.ErrBookingNotFound
}

func (s *mockTxStore) UpdatePaymentOnWebhook(ctx context.Context, params domain.UpdatePaymentWebhookParams) (*domain.PaymentSnapshot, error) {
	for _, p := range s.repo.payments {
		if p.ID == params.PaymentID {
			p.Status = params.Status
			if params.PaymentMethod != "" {
				pm := params.PaymentMethod
				p.PaymentMethod = &pm
			}
			if params.TransactionID != "" {
				tx := params.TransactionID
				p.TransactionID = &tx
			}
			p.RawPayload = params.RawPayload
			p.PaidAt = params.PaidAt
			p.UpdatedAt = time.Now().UTC()
			copyP := *p
			return &copyP, nil
		}
	}
	return nil, domain.ErrPaymentNotFound
}

func (s *mockTxStore) DecrementTicketCategoryAvailableQuantity(ctx context.Context, categoryID uuid.UUID, qty int32) error {
	avail, ok := s.repo.categoryStock[categoryID]
	if !ok || avail < qty {
		return domain.ErrInsufficientCategoryStock
	}
	s.repo.categoryStock[categoryID] = avail - qty
	return nil
}

func (s *mockTxStore) CreateOutboxEvent(ctx context.Context, aggregateType, aggregateID, eventType string, payload []byte) (*domain.OutboxEvent, error) {
	ev := &domain.OutboxEvent{
		ID:            uuid.New(),
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		EventType:     eventType,
		Payload:       payload,
		CreatedAt:     time.Now().UTC(),
	}
	s.repo.outboxEvents = append(s.repo.outboxEvents, ev)
	return ev, nil
}

func (s *mockTxStore) CreateRefundRequest(ctx context.Context, bookingID uuid.UUID, paymentID uuid.UUID, amount float64, reason string) (*domain.RefundRequest, error) {
	req := &domain.RefundRequest{
		ID:        uuid.New(),
		BookingID: bookingID,
		PaymentID: &paymentID,
		Amount:    amount,
		Reason:    reason,
		Status:    domain.RefundStatusPending,
		CreatedAt: time.Now().UTC(),
	}
	s.repo.refundRequests = append(s.repo.refundRequests, req)
	return req, nil
}

func seedBookingAndPayment(repo *mockPaymentRepo, status domain.BookingStatus, expiresAt time.Time) (*domain.BookingSnapshot, *domain.PaymentSnapshot) {
	catID := uuid.New()
	repo.categoryStock[catID] = 50

	booking := &domain.BookingSnapshot{
		ID:               uuid.New(),
		BookingCode:      "BK-WEBHOOK-001",
		IdempotencyKey:   "idem-" + uuid.NewString(),
		UserID:           uuid.New(),
		TicketCategoryID: catID,
		Quantity:         2,
		TotalAmount:      500000,
		Status:           status,
		ExpiresAt:        expiresAt,
		CreatedAt:        time.Now().UTC(),
		UpdatedAt:        time.Now().UTC(),
	}

	payment := &domain.PaymentSnapshot{
		ID:             uuid.New(),
		BookingID:      booking.ID,
		PaymentGateway: "MOCK_PG",
		Amount:         500000,
		Status:         domain.PaymentStatusPending,
		CreatedAt:      time.Now().UTC(),
		UpdatedAt:      time.Now().UTC(),
	}

	repo.bookings[booking.BookingCode] = booking
	repo.payments[booking.ID] = payment
	return booking, payment
}

func TestPaymentUsecase_NormalPayment(t *testing.T) {
	repo := newMockPaymentRepo()
	booking, _ := seedBookingAndPayment(repo, domain.BookingStatusPending, time.Now().UTC().Add(15*time.Minute))

	pg := paymentgw.NewMockPaymentGateway("webhook-secret-32-chars-minimum-len")
	uc := usecase.NewPaymentUsecase(repo, pg)

	sig := pg.GenerateSignature(booking.BookingCode, booking.TotalAmount, "SUCCESS")
	res, err := uc.HandleWebhook(context.Background(), usecase.PaymentWebhookCommand{
		BookingCode:   booking.BookingCode,
		TransactionID: "TXN-123",
		PaymentMethod: "QRIS",
		Amount:        booking.TotalAmount,
		Status:        "SUCCESS",
		Signature:     sig,
		RawPayload:    []byte(`{"booking_code":"BK-WEBHOOK-001","status":"SUCCESS"}`),
	})
	if err != nil {
		t.Fatalf("unexpected error processing normal payment: %v", err)
	}

	if res.BookingStatus != domain.BookingStatusPaid {
		t.Errorf("expected booking status PAID, got %s", res.BookingStatus)
	}
	if res.PaymentStatus != domain.PaymentStatusSuccess {
		t.Errorf("expected payment status SUCCESS, got %s", res.PaymentStatus)
	}
	if res.Duplicate {
		t.Error("expected Duplicate to be false")
	}
	if res.NeedRefund {
		t.Error("expected NeedRefund to be false")
	}
	if res.OutboxEventID == nil {
		t.Fatal("expected non-nil OutboxEventID")
	}

	// Verify DB state updates
	if repo.bookings[booking.BookingCode].Status != domain.BookingStatusPaid {
		t.Errorf("expected persisted booking status PAID, got %s", repo.bookings[booking.BookingCode].Status)
	}
	if repo.payments[booking.ID].Status != domain.PaymentStatusSuccess {
		t.Errorf("expected persisted payment status SUCCESS, got %s", repo.payments[booking.ID].Status)
	}
	if repo.categoryStock[booking.TicketCategoryID] != 48 {
		t.Errorf("expected available_quantity decremented to 48, got %d", repo.categoryStock[booking.TicketCategoryID])
	}
	if len(repo.outboxEvents) != 1 {
		t.Fatalf("expected 1 outbox event, got %d", len(repo.outboxEvents))
	}
	if repo.outboxEvents[0].EventType != domain.EventTypeOrderPaid {
		t.Errorf("expected event type OrderPaid, got %s", repo.outboxEvents[0].EventType)
	}

	var payload domain.OrderPaidEvent
	if err := json.Unmarshal(repo.outboxEvents[0].Payload, &payload); err != nil {
		t.Fatalf("failed to unmarshal outbox payload: %v", err)
	}
	if payload.BookingID != booking.ID || payload.Quantity != booking.Quantity {
		t.Errorf("unexpected outbox payload: %+v", payload)
	}
	if len(repo.refundRequests) != 0 {
		t.Errorf("expected 0 refund requests, got %d", len(repo.refundRequests))
	}
}

func TestPaymentUsecase_DuplicateWebhook(t *testing.T) {
	repo := newMockPaymentRepo()
	booking, _ := seedBookingAndPayment(repo, domain.BookingStatusPending, time.Now().UTC().Add(15*time.Minute))

	pg := paymentgw.NewMockPaymentGateway("webhook-secret-32-chars-minimum-len")
	uc := usecase.NewPaymentUsecase(repo, pg)

	sig := pg.GenerateSignature(booking.BookingCode, booking.TotalAmount, "SUCCESS")
	cmd := usecase.PaymentWebhookCommand{
		BookingCode:   booking.BookingCode,
		TransactionID: "TXN-123",
		PaymentMethod: "VA_BCA",
		Amount:        booking.TotalAmount,
		Status:        "SUCCESS",
		Signature:     sig,
	}

	// First webhook -> processed normally
	res1, err := uc.HandleWebhook(context.Background(), cmd)
	if err != nil {
		t.Fatalf("unexpected error on first webhook: %v", err)
	}
	if res1.Duplicate {
		t.Fatal("first webhook must not be marked duplicate")
	}

	// Second webhook (Duplicate) -> idempotent, no stock decrement, no second outbox event
	res2, err := uc.HandleWebhook(context.Background(), cmd)
	if err != nil {
		t.Fatalf("unexpected error on duplicate webhook: %v", err)
	}
	if !res2.Duplicate {
		t.Error("expected second webhook to be marked Duplicate=true")
	}
	if res2.BookingStatus != domain.BookingStatusPaid {
		t.Errorf("expected booking status PAID, got %s", res2.BookingStatus)
	}
	if repo.categoryStock[booking.TicketCategoryID] != 48 {
		t.Errorf("stock must not be decremented twice; expected 48, got %d", repo.categoryStock[booking.TicketCategoryID])
	}
	if len(repo.outboxEvents) != 1 {
		t.Errorf("must not insert duplicate outbox events; expected 1, got %d", len(repo.outboxEvents))
	}
}

func TestPaymentUsecase_LatePayment_ExpiredStatus(t *testing.T) {
	repo := newMockPaymentRepo()
	booking, _ := seedBookingAndPayment(repo, domain.BookingStatusExpired, time.Now().UTC().Add(-5*time.Minute))

	pg := paymentgw.NewMockPaymentGateway("webhook-secret-32-chars-minimum-len")
	uc := usecase.NewPaymentUsecase(repo, pg)

	sig := pg.GenerateSignature(booking.BookingCode, booking.TotalAmount, "SUCCESS")
	res, err := uc.HandleWebhook(context.Background(), usecase.PaymentWebhookCommand{
		BookingCode:   booking.BookingCode,
		TransactionID: "TXN-LATE-1",
		PaymentMethod: "VA_MANDIRI",
		Amount:        booking.TotalAmount,
		Status:        "SUCCESS",
		Signature:     sig,
	})
	if err != nil {
		t.Fatalf("unexpected error on late payment: %v", err)
	}

	if res.BookingStatus != domain.BookingStatusNeedRefund {
		t.Errorf("expected booking status NEED_REFUND, got %s", res.BookingStatus)
	}
	if !res.NeedRefund {
		t.Error("expected NeedRefund to be true")
	}
	if res.RefundID == nil {
		t.Fatal("expected non-nil RefundID")
	}
	if res.OutboxEventID != nil {
		t.Error("must not emit OrderPaid outbox event on late payment")
	}
	if len(repo.outboxEvents) != 0 {
		t.Errorf("expected 0 outbox events, got %d", len(repo.outboxEvents))
	}
	if len(repo.refundRequests) != 1 {
		t.Fatalf("expected 1 refund request, got %d", len(repo.refundRequests))
	}
	if repo.refundRequests[0].Amount != booking.TotalAmount {
		t.Errorf("expected refund amount %f, got %f", booking.TotalAmount, repo.refundRequests[0].Amount)
	}
	if repo.categoryStock[booking.TicketCategoryID] != 50 {
		t.Errorf("category available_quantity must stay untouched (50), got %d", repo.categoryStock[booking.TicketCategoryID])
	}
}

func TestPaymentUsecase_LatePayment_PendingPastExpiresAt(t *testing.T) {
	repo := newMockPaymentRepo()
	// Sweeper hasn't flipped status yet, but expires_at already passed
	booking, _ := seedBookingAndPayment(repo, domain.BookingStatusPending, time.Now().UTC().Add(-1*time.Minute))

	pg := paymentgw.NewMockPaymentGateway("webhook-secret-32-chars-minimum-len")
	uc := usecase.NewPaymentUsecase(repo, pg)

	sig := pg.GenerateSignature(booking.BookingCode, booking.TotalAmount, "SUCCESS")
	res, err := uc.HandleWebhook(context.Background(), usecase.PaymentWebhookCommand{
		BookingCode: booking.BookingCode,
		Amount:      booking.TotalAmount,
		Status:      "SUCCESS",
		Signature:   sig,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.BookingStatus != domain.BookingStatusNeedRefund || !res.NeedRefund {
		t.Errorf("expected NEED_REFUND for expired pending booking, got %+v", res)
	}
	if len(repo.refundRequests) != 1 {
		t.Errorf("expected 1 refund request, got %d", len(repo.refundRequests))
	}
}

func TestPaymentUsecase_InvalidSignature(t *testing.T) {
	repo := newMockPaymentRepo()
	booking, _ := seedBookingAndPayment(repo, domain.BookingStatusPending, time.Now().UTC().Add(15*time.Minute))

	pg := paymentgw.NewMockPaymentGateway("webhook-secret-32-chars-minimum-len")
	uc := usecase.NewPaymentUsecase(repo, pg)

	_, err := uc.HandleWebhook(context.Background(), usecase.PaymentWebhookCommand{
		BookingCode: booking.BookingCode,
		Amount:      booking.TotalAmount,
		Status:      "SUCCESS",
		Signature:   "tampered-signature",
	})
	if !errors.Is(err, domain.ErrInvalidSignature) {
		t.Fatalf("expected ErrInvalidSignature, got %v", err)
	}
	if repo.txCalls != 0 {
		t.Errorf("must not open DB transaction when signature is invalid, got %d txCalls", repo.txCalls)
	}
}
