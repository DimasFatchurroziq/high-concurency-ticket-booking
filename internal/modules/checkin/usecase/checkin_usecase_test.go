package usecase_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/checkin/domain"
	"ticket-booking-go/internal/modules/checkin/usecase"
)

// atomicMockCheckInRepo simulates PostgreSQL row-level locking on
// UPDATE tickets SET status = 'USED' WHERE ticket_code = $1 AND status = 'ACTIVE'.
type atomicMockCheckInRepo struct {
	mu      sync.Mutex
	tickets map[string]*domain.Ticket
}

func newAtomicMockCheckInRepo() *atomicMockCheckInRepo {
	return &atomicMockCheckInRepo{
		tickets: make(map[string]*domain.Ticket),
	}
}

func (r *atomicMockCheckInRepo) AtomicCheckIn(ctx context.Context, ticketCode string, staffID uuid.UUID) (*domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	tk, ok := r.tickets[ticketCode]
	if !ok {
		return nil, domain.ErrTicketNotFound
	}

	switch tk.Status {
	case domain.TicketStatusActive:
		now := time.Now().UTC()
		tk.Status = domain.TicketStatusUsed
		tk.CheckedInAt = &now
		tk.CheckedInBy = &staffID
		tk.UpdatedAt = now
		copyTk := *tk
		return &copyTk, nil
	case domain.TicketStatusUsed:
		return nil, domain.ErrTicketAlreadyUsed
	case domain.TicketStatusRevoked:
		return nil, domain.ErrTicketRevoked
	default:
		return nil, domain.ErrTicketAlreadyUsed
	}
}

func (r *atomicMockCheckInRepo) FindByCode(ctx context.Context, ticketCode string) (*domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tk, ok := r.tickets[ticketCode]
	if !ok {
		return nil, domain.ErrTicketNotFound
	}
	copyTk := *tk
	return &copyTk, nil
}

func (r *atomicMockCheckInRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]*domain.Ticket, error) {
	return nil, nil
}

func TestCheckInUsecase_ParallelDoubleScan_AllowsExactlyOne(t *testing.T) {
	repo := newAtomicMockCheckInRepo()
	ticketCode := "TKT-CONCURRENT-001"
	repo.tickets[ticketCode] = &domain.Ticket{
		ID:         uuid.New(),
		BookingID:  uuid.New(),
		TicketCode: ticketCode,
		Status:     domain.TicketStatusActive,
	}

	uc := usecase.NewCheckInUsecase(repo)
	staffID := uuid.New()

	const workers = 20
	var wg sync.WaitGroup
	startGate := make(chan struct{})

	var successCount int32
	var alreadyUsedCount int32

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-startGate

			res, err := uc.ScanTicket(context.Background(), usecase.ScanTicketCommand{
				TicketCode: ticketCode,
				StaffID:    staffID,
			})
			if err == nil && res != nil && res.Ticket.Status == domain.TicketStatusUsed {
				atomic.AddInt32(&successCount, 1)
				return
			}
			if errors.Is(err, domain.ErrTicketAlreadyUsed) {
				atomic.AddInt32(&alreadyUsedCount, 1)
				return
			}
			t.Errorf("unexpected error during parallel scan: %v", err)
		}()
	}

	close(startGate)
	wg.Wait()

	// DoD Verification: Scanning the same QR code in parallel must pass EXACTLY 1 request
	if successCount != 1 {
		t.Fatalf("expected exactly 1 successful check-in, got %d", successCount)
	}
	if alreadyUsedCount != workers-1 {
		t.Fatalf("expected %d ErrTicketAlreadyUsed responses, got %d", workers-1, alreadyUsedCount)
	}
}

func TestCheckInUsecase_NotFoundAndRevoked(t *testing.T) {
	repo := newAtomicMockCheckInRepo()
	repo.tickets["TKT-REVOKED"] = &domain.Ticket{
		ID:         uuid.New(),
		TicketCode: "TKT-REVOKED",
		Status:     domain.TicketStatusRevoked,
	}

	uc := usecase.NewCheckInUsecase(repo)
	staffID := uuid.New()

	_, err := uc.ScanTicket(context.Background(), usecase.ScanTicketCommand{
		TicketCode: "TKT-UNKNOWN",
		StaffID:    staffID,
	})
	if !errors.Is(err, domain.ErrTicketNotFound) {
		t.Errorf("expected ErrTicketNotFound, got %v", err)
	}

	_, err = uc.ScanTicket(context.Background(), usecase.ScanTicketCommand{
		TicketCode: "TKT-REVOKED",
		StaffID:    staffID,
	})
	if !errors.Is(err, domain.ErrTicketRevoked) {
		t.Errorf("expected ErrTicketRevoked, got %v", err)
	}
}
