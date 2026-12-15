package usecase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/booking/domain"
	"ticket-booking-go/internal/modules/booking/usecase"
	"ticket-booking-go/internal/platform/paymentgw"
)

type mockBookingRepo struct {
	stock          map[uuid.UUID]int64
	bookings       map[string]*domain.Booking
	payments       map[uuid.UUID]*domain.Payment
	failDBCall     bool
	duplicateKey   bool
	rollbackCount  int
	decrementCount int
}

func newMockBookingRepo() *mockBookingRepo {
	return &mockBookingRepo{
		stock:    make(map[uuid.UUID]int64),
		bookings: make(map[string]*domain.Booking),
		payments: make(map[uuid.UUID]*domain.Payment),
	}
}

func (m *mockBookingRepo) DecrementStockLua(ctx context.Context, categoryID uuid.UUID, quantity int32) (int64, error) {
	m.decrementCount++
	curr, ok := m.stock[categoryID]
	if !ok {
		return -2, nil // not warmed up
	}
	if quantity <= 0 {
		return -3, nil // invalid qty
	}
	if curr < int64(quantity) {
		return -1, nil // sold out
	}
	m.stock[categoryID] = curr - int64(quantity)
	return m.stock[categoryID], nil
}

func (m *mockBookingRepo) RollbackStock(ctx context.Context, categoryID uuid.UUID, quantity int32) error {
	m.rollbackCount++
	m.stock[categoryID] += int64(quantity)
	return nil
}

func (m *mockBookingRepo) GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error) {
	val, ok := m.stock[categoryID]
	if !ok {
		return -1, nil
	}
	return val, nil
}

func (m *mockBookingRepo) CreateBookingWithPayment(
	ctx context.Context,
	booking *domain.Booking,
	payment *domain.Payment,
) (*domain.Booking, *domain.Payment, error) {
	if m.duplicateKey {
		return nil, nil, domain.ErrDuplicateIdempotency
	}
	if m.failDBCall {
		return nil, nil, errors.New("simulated database transaction error")
	}

	booking.ID = uuid.New()
	payment.ID = uuid.New()
	payment.BookingID = booking.ID

	m.bookings[booking.BookingCode] = booking
	m.payments[booking.ID] = payment

	return booking, payment, nil
}

func (m *mockBookingRepo) FindByCode(ctx context.Context, code string) (*domain.Booking, *domain.Payment, error) {
	b, ok := m.bookings[code]
	if !ok {
		return nil, nil, domain.ErrBookingNotFound
	}
	p := m.payments[b.ID]
	return b, p, nil
}

func (m *mockBookingRepo) FindByIdempotencyKey(ctx context.Context, key string) (*domain.Booking, error) {
	for _, b := range m.bookings {
		if b.IdempotencyKey == key {
			return b, nil
		}
	}
	return nil, domain.ErrBookingNotFound
}

type mockCategoryLookup struct {
	prices map[uuid.UUID]float64
}

func (m *mockCategoryLookup) GetCategoryPrice(ctx context.Context, categoryID uuid.UUID) (float64, error) {
	price, ok := m.prices[categoryID]
	if !ok {
		return 0, errors.New("category not found")
	}
	return price, nil
}

func TestBookingUsecase_NormalBooking(t *testing.T) {
	repo := newMockBookingRepo()
	catID := uuid.New()
	repo.stock[catID] = 10

	catLookup := &mockCategoryLookup{prices: map[uuid.UUID]float64{catID: 250000}}
	mockPG := paymentgw.NewMockPaymentGateway("test-secret-key")
	uc := usecase.NewBookingUsecase(repo, catLookup, mockPG)
	ctx := context.Background()

	cmd := usecase.CreateBookingCommand{
		UserID:           uuid.New(),
		TicketCategoryID: catID,
		Quantity:         2,
		IdempotencyKey:   "idem-key-1",
	}

	result, err := uc.CreateBooking(ctx, cmd)
	if err != nil {
		t.Fatalf("unexpected error creating booking: %v", err)
	}

	if result.BookingCode == "" {
		t.Error("expected booking code to be generated")
	}
	if result.TotalAmount != 500000 {
		t.Errorf("expected total amount 500000, got %f", result.TotalAmount)
	}

	// Verify Redis stock was reduced from 10 to 8
	stock, _ := repo.GetStock(ctx, catID)
	if stock != 8 {
		t.Errorf("expected remaining stock 8, got %d", stock)
	}
	if repo.rollbackCount != 0 {
		t.Errorf("expected 0 rollbacks, got %d", repo.rollbackCount)
	}
}

func TestBookingUsecase_SoldOut(t *testing.T) {
	repo := newMockBookingRepo()
	catID := uuid.New()
	repo.stock[catID] = 1 // only 1 ticket available

	catLookup := &mockCategoryLookup{prices: map[uuid.UUID]float64{catID: 250000}}
	mockPG := paymentgw.NewMockPaymentGateway("test-secret-key")
	uc := usecase.NewBookingUsecase(repo, catLookup, mockPG)
	ctx := context.Background()

	cmd := usecase.CreateBookingCommand{
		UserID:           uuid.New(),
		TicketCategoryID: catID,
		Quantity:         2, // requesting 2 tickets -> should fail with Sold Out
		IdempotencyKey:   "idem-key-2",
	}

	_, err := uc.CreateBooking(ctx, cmd)
	if !errors.Is(err, domain.ErrSoldOut) {
		t.Fatalf("expected ErrSoldOut, got: %v", err)
	}

	// Stock must remain 1
	stock, _ := repo.GetStock(ctx, catID)
	if stock != 1 {
		t.Errorf("expected stock to remain 1, got %d", stock)
	}
}

func TestBookingUsecase_CompensatingRollback_OnDBError(t *testing.T) {
	repo := newMockBookingRepo()
	catID := uuid.New()
	initialStock := int64(10)
	repo.stock[catID] = initialStock
	repo.failDBCall = true // simulate DB crash / error

	catLookup := &mockCategoryLookup{prices: map[uuid.UUID]float64{catID: 100000}}
	mockPG := paymentgw.NewMockPaymentGateway("test-secret-key")
	uc := usecase.NewBookingUsecase(repo, catLookup, mockPG)
	ctx := context.Background()

	cmd := usecase.CreateBookingCommand{
		UserID:           uuid.New(),
		TicketCategoryID: catID,
		Quantity:         3,
		IdempotencyKey:   "idem-key-db-fail",
	}

	_, err := uc.CreateBooking(ctx, cmd)
	if err == nil {
		t.Fatal("expected error from simulated DB failure, got nil")
	}

	// Definition of Done (DoD) verification:
	// Simulasi booking gagal di DB tidak mengurangi stok Redis secara permanen!
	finalStock, _ := repo.GetStock(ctx, catID)
	if finalStock != initialStock {
		t.Fatalf("DOD FAILED: expected stock restored to %d, got %d", initialStock, finalStock)
	}
	if repo.rollbackCount != 1 {
		t.Errorf("expected exactly 1 rollback call, got %d", repo.rollbackCount)
	}
}

func TestBookingUsecase_DuplicateIdempotencyKey(t *testing.T) {
	repo := newMockBookingRepo()
	catID := uuid.New()
	repo.stock[catID] = 10
	repo.duplicateKey = true // simulate unique constraint violation on idempotency_key

	catLookup := &mockCategoryLookup{prices: map[uuid.UUID]float64{catID: 100000}}
	mockPG := paymentgw.NewMockPaymentGateway("test-secret-key")
	uc := usecase.NewBookingUsecase(repo, catLookup, mockPG)
	ctx := context.Background()

	cmd := usecase.CreateBookingCommand{
		UserID:           uuid.New(),
		TicketCategoryID: catID,
		Quantity:         2,
		IdempotencyKey:   "duplicate-key",
	}

	_, err := uc.CreateBooking(ctx, cmd)
	if !errors.Is(err, domain.ErrDuplicateIdempotency) {
		t.Fatalf("expected ErrDuplicateIdempotency, got %v", err)
	}

	// Stock must be restored to 10 via compensating rollback
	stock, _ := repo.GetStock(ctx, catID)
	if stock != 10 {
		t.Errorf("expected stock restored to 10, got %d", stock)
	}
}
