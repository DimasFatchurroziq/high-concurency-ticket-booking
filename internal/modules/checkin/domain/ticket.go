package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type TicketStatus string

const (
	TicketStatusActive  TicketStatus = "ACTIVE"
	TicketStatusUsed    TicketStatus = "USED"
	TicketStatusRevoked TicketStatus = "REVOKED"
)

type Ticket struct {
	ID               uuid.UUID    `json:"id"`
	BookingID        uuid.UUID    `json:"booking_id"`
	TicketCode       string       `json:"ticket_code"`
	UserID           uuid.UUID    `json:"user_id"`
	TicketCategoryID uuid.UUID    `json:"ticket_category_id"`
	Status           TicketStatus `json:"status"`
	CheckedInAt      *time.Time   `json:"checked_in_at,omitempty"`
	CheckedInBy      *uuid.UUID   `json:"checked_in_by,omitempty"`
	CreatedAt        time.Time    `json:"created_at"`
	UpdatedAt        time.Time    `json:"updated_at"`
}

var (
	ErrTicketNotFound    = errors.New("ticket not found")
	ErrTicketAlreadyUsed = errors.New("ticket has already been used")
	ErrTicketRevoked     = errors.New("ticket has been revoked")
)

type CheckInRepository interface {
	AtomicCheckIn(ctx context.Context, ticketCode string, staffID uuid.UUID) (*Ticket, error)
	FindByCode(ctx context.Context, ticketCode string) (*Ticket, error)
	FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]*Ticket, error)
}
