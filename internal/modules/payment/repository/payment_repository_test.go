package repository_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"ticket-booking-go/internal/modules/payment/domain"
	"ticket-booking-go/internal/modules/payment/repository"
	"ticket-booking-go/internal/platform/database/sqlc"
)

func TestPaymentRepository_CompleteMappings(t *testing.T) {
	now := time.Now().UTC()
	bookingID := uuid.New()
	paymentID := uuid.New()
	userID := uuid.New()
	catID := uuid.New()
	outboxID := uuid.New()
	refundID := uuid.New()

	var totalAmt pgtype.Numeric
	_ = totalAmt.Scan("750000.00")

	sqlcBooking := sqlc.Booking{
		ID:               bookingID,
		BookingCode:      "BK-MAP-01",
		IdempotencyKey:   "idem-map-01",
		UserID:           userID,
		TicketCategoryID: catID,
		Quantity:         3,
		TotalAmount:      totalAmt,
		Status:           sqlc.BookingStatusPAID,
		ExpiresAt:        pgtype.Timestamptz{Time: now.Add(15 * time.Minute), Valid: true},
		CreatedAt:        pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:        pgtype.Timestamptz{Time: now, Valid: true},
	}

	b := repository.ToDomainBookingSnapshot(sqlcBooking)
	if b.ID != bookingID || b.Status != domain.BookingStatusPaid || b.TotalAmount != 750000.00 || !b.CreatedAt.Equal(now) {
		t.Errorf("incomplete booking mapping: %+v", b)
	}

	sqlcPayment := sqlc.Payment{
		ID:             paymentID,
		BookingID:      bookingID,
		PaymentGateway: "MOCK_PG",
		TransactionID:  pgtype.Text{String: "TXN-MAP", Valid: true},
		PaymentMethod:  pgtype.Text{String: "QRIS", Valid: true},
		PaymentUrl:     pgtype.Text{String: "https://pay.test/BK-MAP-01", Valid: true},
		Amount:         totalAmt,
		Status:         sqlc.PaymentStatusSUCCESS,
		RawPayload:     []byte(`{"ok":true}`),
		PaidAt:         pgtype.Timestamptz{Time: now, Valid: true},
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}

	p := repository.ToDomainPaymentSnapshot(sqlcPayment)
	if p.ID != paymentID || p.Status != domain.PaymentStatusSuccess || p.PaidAt == nil || !p.PaidAt.Equal(now) {
		t.Errorf("incomplete payment mapping: %+v", p)
	}

	sqlcOutbox := sqlc.OutboxEvent{
		ID:            outboxID,
		AggregateType: "booking",
		AggregateID:   bookingID.String(),
		EventType:     "OrderPaid",
		Payload:       []byte(`{"booking_code":"BK-MAP-01"}`),
		ProcessedAt:   pgtype.Timestamptz{Time: now, Valid: true},
		CreatedAt:     pgtype.Timestamptz{Time: now, Valid: true},
	}

	o := repository.ToDomainOutboxEvent(sqlcOutbox)
	if o.ID != outboxID || o.EventType != "OrderPaid" || o.ProcessedAt == nil || !o.ProcessedAt.Equal(now) {
		t.Errorf("incomplete outbox mapping: %+v", o)
	}

	sqlcRefund := sqlc.RefundRequest{
		ID:        refundID,
		BookingID: bookingID,
		PaymentID: pgtype.UUID{Bytes: paymentID, Valid: true},
		Amount:    totalAmt,
		Reason:    "Late payment",
		Status:    sqlc.RefundStatusPENDING,
		CreatedAt: pgtype.Timestamptz{Time: now, Valid: true},
	}

	r := repository.ToDomainRefundRequest(sqlcRefund)
	if r.ID != refundID || r.PaymentID == nil || *r.PaymentID != paymentID || r.Status != domain.RefundStatusPending || r.Amount != 750000.00 {
		t.Errorf("incomplete refund request mapping: %+v", r)
	}
}
