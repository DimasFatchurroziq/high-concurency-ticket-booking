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

type Booking struct {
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

type Payment struct {
	ID             uuid.UUID     `json:"id"`
	BookingID      uuid.UUID     `json:"booking_id"`
	PaymentGateway string        `json:"payment_gateway"`
	TransactionID  *string       `json:"transaction_id,omitempty"`
	PaymentMethod  *string       `json:"payment_method,omitempty"`
	PaymentUrl     *string       `json:"payment_url,omitempty"`
	Amount         float64       `json:"amount"`
	Status         PaymentStatus `json:"status"`
	PaidAt         *time.Time    `json:"paid_at,omitempty"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

type BookingDetail struct {
	Booking *Booking `json:"booking"`
	Payment *Payment `json:"payment,omitempty"`
}

var (
	ErrSoldOut              = errors.New("ticket category is sold out or insufficient stock")
	ErrCategoryNotPublished = errors.New("ticket category is not published or ready for booking")
	ErrInvalidQuantity      = errors.New("requested quantity is invalid")
	ErrBookingNotFound      = errors.New("booking not found")
	ErrDuplicateIdempotency = errors.New("duplicate request: idempotency key already used")
	ErrUnauthorizedBooking  = errors.New("unauthorized to view this booking")
)

type BookingRepository interface {
	DecrementStockLua(ctx context.Context, categoryID uuid.UUID, quantity int32) (int64, error)
	RollbackStock(ctx context.Context, categoryID uuid.UUID, quantity int32) error
	GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error)
	CreateBookingWithPayment(ctx context.Context, booking *Booking, payment *Payment) (*Booking, *Payment, error)
	FindByCode(ctx context.Context, code string) (*Booking, *Payment, error)
	FindByIdempotencyKey(ctx context.Context, key string) (*Booking, error)
}
