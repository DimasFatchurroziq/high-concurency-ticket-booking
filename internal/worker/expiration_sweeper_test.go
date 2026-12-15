package worker_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/zap/zaptest"

	"ticket-booking-go/internal/worker"
)

type mockExpiredBookingStore struct {
	items []worker.ExpiredBookingItem
	err   error
}

func (s *mockExpiredBookingStore) ExpirePendingBatch(ctx context.Context, limit int32) ([]worker.ExpiredBookingItem, error) {
	if s.err != nil {
		return nil, s.err
	}
	if len(s.items) == 0 {
		return nil, nil
	}
	n := int(limit)
	if n > len(s.items) {
		n = len(s.items)
	}
	batch := s.items[:n]
	s.items = s.items[n:]
	return batch, nil
}

type mockStockRestorer struct {
	stock      map[uuid.UUID]int64
	failForCat uuid.UUID
}

func (r *mockStockRestorer) RestoreStock(ctx context.Context, categoryID uuid.UUID, quantity int32) error {
	if r.failForCat != uuid.Nil && r.failForCat == categoryID {
		return errors.New("redis connection error")
	}
	r.stock[categoryID] += int64(quantity)
	return nil
}

func TestExpirationSweeper_SweepOnce_RestoresRedisStock(t *testing.T) {
	catA := uuid.New()
	catB := uuid.New()

	store := &mockExpiredBookingStore{
		items: []worker.ExpiredBookingItem{
			{BookingID: uuid.New(), BookingCode: "BK-EXP-1", TicketCategoryID: catA, Quantity: 2},
			{BookingID: uuid.New(), BookingCode: "BK-EXP-2", TicketCategoryID: catA, Quantity: 3},
			{BookingID: uuid.New(), BookingCode: "BK-EXP-3", TicketCategoryID: catB, Quantity: 1},
		},
	}
	restorer := &mockStockRestorer{
		stock: map[uuid.UUID]int64{
			catA: 10,
			catB: 0,
		},
	}

	sweeper := worker.NewExpirationSweeper(store, restorer, zaptest.NewLogger(t), 0, 50)
	restored, err := sweeper.SweepOnce(context.Background())
	if err != nil {
		t.Fatalf("unexpected error sweeping expired bookings: %v", err)
	}

	if restored != 3 {
		t.Fatalf("expected 3 restored bookings, got %d", restored)
	}
	if restorer.stock[catA] != 15 {
		t.Errorf("expected catA stock restored to 15, got %d", restorer.stock[catA])
	}
	if restorer.stock[catB] != 1 {
		t.Errorf("expected catB stock restored to 1, got %d", restorer.stock[catB])
	}

	// Subsequent sweep with no remaining expired bookings returns 0
	restored2, err := sweeper.SweepOnce(context.Background())
	if err != nil {
		t.Fatalf("unexpected error on empty sweep: %v", err)
	}
	if restored2 != 0 {
		t.Errorf("expected 0 on empty sweep, got %d", restored2)
	}
}

func TestExpirationSweeper_SweepOnce_PartialRedisFailureContinues(t *testing.T) {
	catFail := uuid.New()
	catOK := uuid.New()

	store := &mockExpiredBookingStore{
		items: []worker.ExpiredBookingItem{
			{BookingID: uuid.New(), BookingCode: "BK-EXP-FAIL", TicketCategoryID: catFail, Quantity: 2},
			{BookingID: uuid.New(), BookingCode: "BK-EXP-OK", TicketCategoryID: catOK, Quantity: 4},
		},
	}
	restorer := &mockStockRestorer{
		stock:      map[uuid.UUID]int64{catFail: 0, catOK: 5},
		failForCat: catFail,
	}

	sweeper := worker.NewExpirationSweeper(store, restorer, zaptest.NewLogger(t), 0, 50)
	restored, err := sweeper.SweepOnce(context.Background())
	if err != nil {
		t.Fatalf("unexpected top-level error: %v", err)
	}
	if restored != 1 {
		t.Errorf("expected 1 successful restore, got %d", restored)
	}
	if restorer.stock[catOK] != 9 {
		t.Errorf("expected catOK stock restored to 9, got %d", restorer.stock[catOK])
	}
}
