package repository_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"ticket-booking-go/internal/modules/booking/domain"
	"ticket-booking-go/internal/modules/booking/repository"
	"ticket-booking-go/internal/platform/database/sqlc"
)

func TestToDomainBooking_CompleteMapping(t *testing.T) {
	now := time.Now().UTC()
	bookingID := uuid.New()
	userID := uuid.New()
	categoryID := uuid.New()

	var amtNumeric pgtype.Numeric
	_ = amtNumeric.Scan("500000.00")

	sqlcBooking := sqlc.Booking{
		ID:               bookingID,
		BookingCode:      "BK-TEST-123",
		IdempotencyKey:   "idem-key-abc",
		UserID:           userID,
		TicketCategoryID: categoryID,
		Quantity:         2,
		TotalAmount:      amtNumeric,
		Status:           sqlc.BookingStatusPENDING,
		ExpiresAt:        pgtype.Timestamptz{Time: now.Add(15 * time.Minute), Valid: true},
		CreatedAt:        pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:        pgtype.Timestamptz{Time: now, Valid: true},
	}

	domBooking := repository.ToDomainBooking(sqlcBooking)

	if domBooking.ID != bookingID {
		t.Errorf("expected ID %v, got %v", bookingID, domBooking.ID)
	}
	if domBooking.BookingCode != "BK-TEST-123" {
		t.Errorf("expected code BK-TEST-123, got %s", domBooking.BookingCode)
	}
	if domBooking.IdempotencyKey != "idem-key-abc" {
		t.Errorf("expected idempotency key idem-key-abc, got %s", domBooking.IdempotencyKey)
	}
	if domBooking.UserID != userID {
		t.Errorf("expected user ID %v, got %v", userID, domBooking.UserID)
	}
	if domBooking.TicketCategoryID != categoryID {
		t.Errorf("expected category ID %v, got %v", categoryID, domBooking.TicketCategoryID)
	}
	if domBooking.Quantity != 2 {
		t.Errorf("expected quantity 2, got %d", domBooking.Quantity)
	}
	if domBooking.TotalAmount != 500000.00 {
		t.Errorf("expected total amount 500000, got %f", domBooking.TotalAmount)
	}
	if domBooking.Status != domain.BookingStatusPending {
		t.Errorf("expected status PENDING, got %s", domBooking.Status)
	}
}

func TestToDomainPayment_CompleteMapping(t *testing.T) {
	now := time.Now().UTC()
	paymentID := uuid.New()
	bookingID := uuid.New()

	var amtNumeric pgtype.Numeric
	_ = amtNumeric.Scan("250000.00")

	sqlcPayment := sqlc.Payment{
		ID:             paymentID,
		BookingID:      bookingID,
		PaymentGateway: "MOCK_PG",
		TransactionID:  pgtype.Text{String: "TXN-123", Valid: true},
		PaymentMethod:  pgtype.Text{String: "BANK_TRANSFER", Valid: true},
		PaymentUrl:     pgtype.Text{String: "https://pay.example.com", Valid: true},
		Amount:         amtNumeric,
		Status:         sqlc.PaymentStatusPENDING,
		PaidAt:         pgtype.Timestamptz{Time: now, Valid: true},
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}

	domPayment := repository.ToDomainPayment(sqlcPayment)

	if domPayment.ID != paymentID {
		t.Errorf("expected payment ID %v, got %v", paymentID, domPayment.ID)
	}
	if domPayment.BookingID != bookingID {
		t.Errorf("expected booking ID %v, got %v", bookingID, domPayment.BookingID)
	}
	if domPayment.PaymentGateway != "MOCK_PG" {
		t.Errorf("expected gateway MOCK_PG, got %s", domPayment.PaymentGateway)
	}
	if domPayment.TransactionID == nil || *domPayment.TransactionID != "TXN-123" {
		t.Errorf("expected txn ID TXN-123, got %v", domPayment.TransactionID)
	}
	if domPayment.Amount != 250000.00 {
		t.Errorf("expected amount 250000, got %f", domPayment.Amount)
	}
	if domPayment.Status != domain.PaymentStatusPending {
		t.Errorf("expected status PENDING, got %s", domPayment.Status)
	}
}
