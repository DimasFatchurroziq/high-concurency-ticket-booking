package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	paymentHttp "ticket-booking-go/internal/modules/payment/delivery/http"
	"ticket-booking-go/internal/modules/payment/domain"
	"ticket-booking-go/internal/modules/payment/usecase"
	"ticket-booking-go/internal/platform/paymentgw"
)

type mockHTTPPaymentRepo struct {
	bookings       map[string]*domain.BookingSnapshot
	payments       map[uuid.UUID]*domain.PaymentSnapshot
	categoryStock  map[uuid.UUID]int32
	outboxEvents   []*domain.OutboxEvent
	refundRequests []*domain.RefundRequest
}

func newMockHTTPPaymentRepo() *mockHTTPPaymentRepo {
	return &mockHTTPPaymentRepo{
		bookings:      make(map[string]*domain.BookingSnapshot),
		payments:      make(map[uuid.UUID]*domain.PaymentSnapshot),
		categoryStock: make(map[uuid.UUID]int32),
	}
}

func (m *mockHTTPPaymentRepo) ExecWebhookTx(
	ctx context.Context,
	bookingCode string,
	fn func(ctx context.Context, txStore domain.PaymentTxStore, booking *domain.BookingSnapshot, payment *domain.PaymentSnapshot) error,
) error {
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
	return fn(ctx, &mockHTTPTxStore{repo: m}, &bCopy, &pCopy)
}

type mockHTTPTxStore struct {
	repo *mockHTTPPaymentRepo
}

func (s *mockHTTPTxStore) UpdateBookingStatus(ctx context.Context, bookingID uuid.UUID, status domain.BookingStatus) (*domain.BookingSnapshot, error) {
	for _, b := range s.repo.bookings {
		if b.ID == bookingID {
			b.Status = status
			copyB := *b
			return &copyB, nil
		}
	}
	return nil, domain.ErrBookingNotFound
}

func (s *mockHTTPTxStore) UpdatePaymentOnWebhook(ctx context.Context, params domain.UpdatePaymentWebhookParams) (*domain.PaymentSnapshot, error) {
	for _, p := range s.repo.payments {
		if p.ID == params.PaymentID {
			p.Status = params.Status
			p.RawPayload = params.RawPayload
			p.PaidAt = params.PaidAt
			copyP := *p
			return &copyP, nil
		}
	}
	return nil, domain.ErrPaymentNotFound
}

func (s *mockHTTPTxStore) DecrementTicketCategoryAvailableQuantity(ctx context.Context, categoryID uuid.UUID, qty int32) error {
	avail := s.repo.categoryStock[categoryID]
	if avail < qty {
		return domain.ErrInsufficientCategoryStock
	}
	s.repo.categoryStock[categoryID] = avail - qty
	return nil
}

func (s *mockHTTPTxStore) CreateOutboxEvent(ctx context.Context, aggregateType, aggregateID, eventType string, payload []byte) (*domain.OutboxEvent, error) {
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

func (s *mockHTTPTxStore) CreateRefundRequest(ctx context.Context, bookingID uuid.UUID, paymentID uuid.UUID, amount float64, reason string) (*domain.RefundRequest, error) {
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

func setupPaymentHTTPTest() (http.Handler, *mockHTTPPaymentRepo, *paymentgw.MockPaymentGateway) {
	repo := newMockHTTPPaymentRepo()
	pg := paymentgw.NewMockPaymentGateway("webhook-secret-32-chars-minimum-len")
	uc := usecase.NewPaymentUsecase(repo, pg)
	handler := paymentHttp.NewPaymentHandler(uc)

	r := chi.NewRouter()
	paymentHttp.RegisterRoutes(r, handler)
	return r, repo, pg
}

func TestPaymentDelivery_WebhookScenarios(t *testing.T) {
	router, repo, pg := setupPaymentHTTPTest()

	catID := uuid.New()
	repo.categoryStock[catID] = 10

	// 1. Seed PENDING booking
	normalBooking := &domain.BookingSnapshot{
		ID:               uuid.New(),
		BookingCode:      "BK-HTTP-001",
		IdempotencyKey:   "idem-http-1",
		UserID:           uuid.New(),
		TicketCategoryID: catID,
		Quantity:         2,
		TotalAmount:      300000,
		Status:           domain.BookingStatusPending,
		ExpiresAt:        time.Now().UTC().Add(15 * time.Minute),
	}
	repo.bookings[normalBooking.BookingCode] = normalBooking
	repo.payments[normalBooking.ID] = &domain.PaymentSnapshot{
		ID:        uuid.New(),
		BookingID: normalBooking.ID,
		Amount:    300000,
		Status:    domain.PaymentStatusPending,
	}

	payload := map[string]interface{}{
		"booking_code":   normalBooking.BookingCode,
		"transaction_id": "TXN-HTTP-1",
		"payment_method": "QRIS",
		"amount":         300000.0,
		"status":         "SUCCESS",
	}
	body, _ := json.Marshal(payload)

	// Case A: Invalid X-Signature -> 401 Unauthorized
	reqBadSig := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments", bytes.NewReader(body))
	reqBadSig.Header.Set("Content-Type", "application/json")
	reqBadSig.Header.Set("X-Signature", "invalid-signature")
	recBadSig := httptest.NewRecorder()
	router.ServeHTTP(recBadSig, reqBadSig)
	if recBadSig.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized for invalid signature, got %d", recBadSig.Code)
	}

	// Case B: Normal Payment -> 200 OK (PAID + Outbox)
	validSig := pg.GenerateSignature(normalBooking.BookingCode, 300000.0, "SUCCESS")
	reqNormal := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments", bytes.NewReader(body))
	reqNormal.Header.Set("Content-Type", "application/json")
	reqNormal.Header.Set("X-Signature", validSig)
	recNormal := httptest.NewRecorder()
	router.ServeHTTP(recNormal, reqNormal)
	if recNormal.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for normal payment, got %d: %s", recNormal.Code, recNormal.Body.String())
	}

	var respNormal struct {
		Success bool                         `json:"success"`
		Data    usecase.PaymentWebhookResult `json:"data"`
	}
	_ = json.Unmarshal(recNormal.Body.Bytes(), &respNormal)
	if respNormal.Data.BookingStatus != domain.BookingStatusPaid || respNormal.Data.Duplicate {
		t.Errorf("unexpected normal payment response: %+v", respNormal.Data)
	}

	// Case C: Duplicate Webhook -> 200 OK (Idempotent, duplicate=true)
	reqDup := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments", bytes.NewReader(body))
	reqDup.Header.Set("Content-Type", "application/json")
	reqDup.Header.Set("X-Signature", validSig)
	recDup := httptest.NewRecorder()
	router.ServeHTTP(recDup, reqDup)
	if recDup.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for duplicate webhook, got %d", recDup.Code)
	}

	var respDup struct {
		Success bool                         `json:"success"`
		Data    usecase.PaymentWebhookResult `json:"data"`
	}
	_ = json.Unmarshal(recDup.Body.Bytes(), &respDup)
	if !respDup.Data.Duplicate {
		t.Errorf("expected duplicate=true, got %+v", respDup.Data)
	}

	// Case D: Late Payment (EXPIRED) -> 200 OK (NEED_REFUND + refund_requests)
	expiredBooking := &domain.BookingSnapshot{
		ID:               uuid.New(),
		BookingCode:      "BK-HTTP-EXP",
		IdempotencyKey:   "idem-http-exp",
		UserID:           uuid.New(),
		TicketCategoryID: catID,
		Quantity:         1,
		TotalAmount:      150000,
		Status:           domain.BookingStatusExpired,
		ExpiresAt:        time.Now().UTC().Add(-10 * time.Minute),
	}
	repo.bookings[expiredBooking.BookingCode] = expiredBooking
	repo.payments[expiredBooking.ID] = &domain.PaymentSnapshot{
		ID:        uuid.New(),
		BookingID: expiredBooking.ID,
		Amount:    150000,
		Status:    domain.PaymentStatusPending,
	}

	expPayload := map[string]interface{}{
		"booking_code":   expiredBooking.BookingCode,
		"transaction_id": "TXN-HTTP-EXP",
		"payment_method": "VA_BNI",
		"amount":         150000.0,
		"status":         "SUCCESS",
	}
	expBody, _ := json.Marshal(expPayload)
	expSig := pg.GenerateSignature(expiredBooking.BookingCode, 150000.0, "SUCCESS")

	reqLate := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/payments", bytes.NewReader(expBody))
	reqLate.Header.Set("Content-Type", "application/json")
	reqLate.Header.Set("X-Signature", expSig)
	recLate := httptest.NewRecorder()
	router.ServeHTTP(recLate, reqLate)
	if recLate.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for late payment, got %d: %s", recLate.Code, recLate.Body.String())
	}

	var respLate struct {
		Success bool                         `json:"success"`
		Data    usecase.PaymentWebhookResult `json:"data"`
	}
	_ = json.Unmarshal(recLate.Body.Bytes(), &respLate)
	if !respLate.Data.NeedRefund || respLate.Data.BookingStatus != domain.BookingStatusNeedRefund {
		t.Errorf("expected NEED_REFUND response, got %+v", respLate.Data)
	}
	if len(repo.refundRequests) != 1 {
		t.Errorf("expected 1 refund request, got %d", len(repo.refundRequests))
	}
}
