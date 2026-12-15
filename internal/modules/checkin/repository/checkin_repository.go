package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"ticket-booking-go/internal/modules/checkin/domain"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type CheckInRepository struct {
	queries *sqlc.Queries
}

func NewCheckInRepository(queries *sqlc.Queries) *CheckInRepository {
	return &CheckInRepository{queries: queries}
}

func ToDomainTicket(t sqlc.Ticket) *domain.Ticket {
	var checkedInAt *time.Time
	if t.CheckedInAt.Valid {
		ts := t.CheckedInAt.Time
		checkedInAt = &ts
	}

	var checkedInBy *uuid.UUID
	if t.CheckedInBy.Valid {
		id := uuid.UUID(t.CheckedInBy.Bytes)
		checkedInBy = &id
	}

	return &domain.Ticket{
		ID:               t.ID,
		BookingID:        t.BookingID,
		TicketCode:       t.TicketCode,
		UserID:           t.UserID,
		TicketCategoryID: t.TicketCategoryID,
		Status:           domain.TicketStatus(t.Status),
		CheckedInAt:      checkedInAt,
		CheckedInBy:      checkedInBy,
		CreatedAt:        t.CreatedAt.Time,
		UpdatedAt:        t.UpdatedAt.Time,
	}
}

// AtomicCheckIn atomically transitions a ticket from ACTIVE to USED using
// UPDATE ... WHERE ticket_code = $1 AND status = 'ACTIVE' RETURNING *.
func (r *CheckInRepository) AtomicCheckIn(ctx context.Context, ticketCode string, staffID uuid.UUID) (*domain.Ticket, error) {
	updated, err := r.queries.CheckInTicket(ctx, sqlc.CheckInTicketParams{
		TicketCode:  ticketCode,
		CheckedInBy: pgtype.UUID{Bytes: staffID, Valid: staffID != uuid.Nil},
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			existing, findErr := r.queries.GetTicketByCode(ctx, ticketCode)
			if findErr != nil {
				if errors.Is(findErr, pgx.ErrNoRows) {
					return nil, domain.ErrTicketNotFound
				}
				return nil, fmt.Errorf("failed to inspect ticket state: %w", findErr)
			}

			switch domain.TicketStatus(existing.Status) {
			case domain.TicketStatusUsed:
				return nil, domain.ErrTicketAlreadyUsed
			case domain.TicketStatusRevoked:
				return nil, domain.ErrTicketRevoked
			default:
				return nil, domain.ErrTicketAlreadyUsed
			}
		}
		return nil, fmt.Errorf("failed to check in ticket: %w", err)
	}

	return ToDomainTicket(updated), nil
}

func (r *CheckInRepository) FindByCode(ctx context.Context, ticketCode string) (*domain.Ticket, error) {
	t, err := r.queries.GetTicketByCode(ctx, ticketCode)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrTicketNotFound
		}
		return nil, fmt.Errorf("failed to get ticket by code: %w", err)
	}
	return ToDomainTicket(t), nil
}

func (r *CheckInRepository) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]*domain.Ticket, error) {
	rows, err := r.queries.GetTicketsByBookingID(ctx, bookingID)
	if err != nil {
		return nil, fmt.Errorf("failed to list tickets by booking id: %w", err)
	}

	tickets := make([]*domain.Ticket, len(rows))
	for i, row := range rows {
		tickets[i] = ToDomainTicket(row)
	}
	return tickets, nil
}
