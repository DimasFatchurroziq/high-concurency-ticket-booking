package repository_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"ticket-booking-go/internal/modules/checkin/domain"
	"ticket-booking-go/internal/modules/checkin/repository"
	"ticket-booking-go/internal/platform/database/sqlc"
)

func TestToDomainTicket_CompleteMapping(t *testing.T) {
	now := time.Now().UTC()
	ticketID := uuid.New()
	bookingID := uuid.New()
	userID := uuid.New()
	catID := uuid.New()
	staffID := uuid.New()

	sqlcTicket := sqlc.Ticket{
		ID:               ticketID,
		BookingID:        bookingID,
		TicketCode:       "TKT-ABCDEF1234",
		UserID:           userID,
		TicketCategoryID: catID,
		Status:           sqlc.TicketStatusUSED,
		CheckedInAt:      pgtype.Timestamptz{Time: now, Valid: true},
		CheckedInBy:      pgtype.UUID{Bytes: staffID, Valid: true},
		CreatedAt:        pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:        pgtype.Timestamptz{Time: now, Valid: true},
	}

	tk := repository.ToDomainTicket(sqlcTicket)

	if tk.ID != ticketID || tk.BookingID != bookingID || tk.TicketCode != "TKT-ABCDEF1234" {
		t.Errorf("incomplete identifier mapping: %+v", tk)
	}
	if tk.UserID != userID || tk.TicketCategoryID != catID {
		t.Errorf("incomplete foreign key mapping: %+v", tk)
	}
	if tk.Status != domain.TicketStatusUsed {
		t.Errorf("expected status USED, got %s", tk.Status)
	}
	if tk.CheckedInAt == nil || !tk.CheckedInAt.Equal(now) {
		t.Errorf("expected CheckedInAt %v, got %v", now, tk.CheckedInAt)
	}
	if tk.CheckedInBy == nil || *tk.CheckedInBy != staffID {
		t.Errorf("expected CheckedInBy %v, got %v", staffID, tk.CheckedInBy)
	}
	if !tk.CreatedAt.Equal(now) || !tk.UpdatedAt.Equal(now) {
		t.Errorf("incomplete timestamps: %+v", tk)
	}
}
