package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type BookingStatus string

const (
	BookingStatusPending    BookingStatus = "PENDING"
	BookingStatusPaid       BookingStatus = "PAID"
	BookingStatusExpired    BookingStatus = "EXPIRED"
	BookingStatusCancelled  BookingStatus = "CANCELLED"
	BookingStatusNeedRefund BookingStatus = "NEED_REFUND"
)

type PaymentStatus string

const (
	PaymentStatusPending PaymentStatus = "PENDING"
	PaymentStatusSuccess PaymentStatus = "SUCCESS"
	PaymentStatusFailed  PaymentStatus = "FAILED"
	PaymentStatusExpired PaymentStatus = "EXPIRED"
)

type RefundStatus string

const (
	RefundStatusPending   RefundStatus = "PENDING"
	RefundStatusProcessed RefundStatus = "PROCESSED"
	RefundStatusRejected  RefundStatus = "REJECTED"
)

const (
	AggregateTypeBooking = "booking"
	EventTypeOrderPaid   = "OrderPaid"
)

type BookingSnapshot struct {
	ID               uuid.UUID     `json:"id"`
	BookingCode      string        `json:"booking_code"`
	IdempotencyKey   string        `json:"idempotency_key"`
	UserID           uuid.UUID     `json:"user_id"`
	TicketCategoryID uuid.UUID     `json:"ticket_category_id"`
	Quantity         int32         `json:"quantity"`
	TotalAmount      float64       `json:"total_amount"`
	Status           BookingStatus `json:"status"`
	ExpiresAt        time.Time     `json:"expires_at"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

type PaymentSnapshot struct {
	ID             uuid.UUID     `json:"id"`
	BookingID      uuid.UUID     `json:"booking_id"`
	PaymentGateway string        `json:"payment_gateway"`
	TransactionID  *string       `json:"transaction_id,omitempty"`
	PaymentMethod  *string       `json:"payment_method,omitempty"`
	PaymentURL     *string       `json:"payment_url,omitempty"`
	Amount         float64       `json:"amount"`
	Status         PaymentStatus `json:"status"`
	RawPayload     []byte        `json:"raw_payload,omitempty"`
	PaidAt         *time.Time    `json:"paid_at,omitempty"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

type OutboxEvent struct {
	ID            uuid.UUID  `json:"id"`
	AggregateType string     `json:"aggregate_type"`
	AggregateID   string     `json:"aggregate_id"`
	EventType     string     `json:"event_type"`
	Payload       []byte     `json:"payload"`
	ProcessedAt   *time.Time `json:"processed_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

type RefundRequest struct {
	ID        uuid.UUID    `json:"id"`
	BookingID uuid.UUID    `json:"booking_id"`
	PaymentID *uuid.UUID   `json:"payment_id,omitempty"`
	Amount    float64      `json:"amount"`
	Reason    string       `json:"reason"`
	Status    RefundStatus `json:"status"`
	CreatedAt time.Time    `json:"created_at"`
}

type OrderPaidEvent struct {
	BookingID        uuid.UUID `json:"booking_id"`
	BookingCode      string    `json:"booking_code"`
	UserID           uuid.UUID `json:"user_id"`
	TicketCategoryID uuid.UUID `json:"ticket_category_id"`
	Quantity         int32     `json:"quantity"`
	TotalAmount      float64   `json:"total_amount"`
	PaidAt           time.Time `json:"paid_at"`
}

var (
	ErrInvalidSignature          = errors.New("invalid webhook signature")
	ErrBookingNotFound           = errors.New("booking not found")
	ErrPaymentNotFound           = errors.New("payment not found")
	ErrAmountMismatch            = errors.New("payment amount does not match booking total amount")
	ErrInsufficientCategoryStock = errors.New("insufficient ticket category available quantity")
	ErrUnsupportedPaymentStatus  = errors.New("unsupported webhook payment status")
)

type UpdatePaymentWebhookParams struct {
	PaymentID     uuid.UUID
	Status        PaymentStatus
	PaymentMethod string
	TransactionID string
	RawPayload    []byte
	PaidAt        *time.Time
}

// PaymentTxStore defines transactional DB operations available while holding row locks.
type PaymentTxStore interface {
	UpdateBookingStatus(ctx context.Context, bookingID uuid.UUID, status BookingStatus) (*BookingSnapshot, error)
	UpdatePaymentOnWebhook(ctx context.Context, params UpdatePaymentWebhookParams) (*PaymentSnapshot, error)
	DecrementTicketCategoryAvailableQuantity(ctx context.Context, categoryID uuid.UUID, qty int32) error
	CreateOutboxEvent(ctx context.Context, aggregateType, aggregateID, eventType string, payload []byte) (*OutboxEvent, error)
	CreateRefundRequest(ctx context.Context, bookingID uuid.UUID, paymentID uuid.UUID, amount float64, reason string) (*RefundRequest, error)
}

type PaymentRepository interface {
	ExecWebhookTx(
		ctx context.Context,
		bookingCode string,
		fn func(ctx context.Context, txStore PaymentTxStore, booking *BookingSnapshot, payment *PaymentSnapshot) error,
	) error
}
