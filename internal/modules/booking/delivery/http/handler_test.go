package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	bookingHttp "ticket-booking-go/internal/modules/booking/delivery/http"
	"ticket-booking-go/internal/modules/booking/domain"
	"ticket-booking-go/internal/modules/booking/usecase"
	iamDomain "ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/paymentgw"
	"ticket-booking-go/internal/platform/security"
)

type mockBookingRepo struct {
	stock    map[uuid.UUID]int64
	bookings map[string]*domain.Booking
	payments map[uuid.UUID]*domain.Payment
}

func newMockBookingRepo() *mockBookingRepo {
	return &mockBookingRepo{
		stock:    make(map[uuid.UUID]int64),
		bookings: make(map[string]*domain.Booking),
		payments: make(map[uuid.UUID]*domain.Payment),
	}
}

func (m *mockBookingRepo) DecrementStockLua(ctx context.Context, categoryID uuid.UUID, quantity int32) (int64, error) {
	curr, ok := m.stock[categoryID]
	if !ok {
		return -2, nil
	}
	if curr < int64(quantity) {
		return -1, nil // sold out
	}
	m.stock[categoryID] = curr - int64(quantity)
	return m.stock[categoryID], nil
}

func (m *mockBookingRepo) RollbackStock(ctx context.Context, categoryID uuid.UUID, quantity int32) error {
	m.stock[categoryID] += int64(quantity)
	return nil
}

func (m *mockBookingRepo) GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error) {
	return m.stock[categoryID], nil
}

func (m *mockBookingRepo) CreateBookingWithPayment(
	ctx context.Context,
	booking *domain.Booking,
	payment *domain.Payment,
) (*domain.Booking, *domain.Payment, error) {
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
	return b, m.payments[b.ID], nil
}

func (m *mockBookingRepo) FindByIdempotencyKey(ctx context.Context, key string) (*domain.Booking, error) {
	return nil, domain.ErrBookingNotFound
}

type mockCategoryLookup struct {
	prices map[uuid.UUID]float64
}

func (m *mockCategoryLookup) GetCategoryPrice(ctx context.Context, categoryID uuid.UUID) (float64, error) {
	return m.prices[categoryID], nil
}

func setupBookingTestServer() (http.Handler, *security.JWTManager, *mockBookingRepo, uuid.UUID) {
	repo := newMockBookingRepo()
	catID := uuid.New()
	repo.stock[catID] = 5

	catLookup := &mockCategoryLookup{prices: map[uuid.UUID]float64{catID: 150000}}
	mockPG := paymentgw.NewMockPaymentGateway("test-secret-key")
	uc := usecase.NewBookingUsecase(repo, catLookup, mockPG)
	handler := bookingHttp.NewBookingHandler(uc)

	jwtManager := security.NewJWTManager("test-jwt-secret-min-32-chars-long-security", 1*time.Hour)
	authMiddleware := middleware.IsAuthenticated(jwtManager)

	// Mock idempotency pass-through for test router
	idempotencyMiddleware := func(next http.Handler) http.Handler {
		return next
	}

	r := chi.NewRouter()
	bookingHttp.RegisterRoutes(r, handler, authMiddleware, idempotencyMiddleware)

	return r, jwtManager, repo, catID
}

func TestBookingDelivery_CreateAndGet(t *testing.T) {
	router, jwtManager, repo, catID := setupBookingTestServer()

	userID := uuid.New()
	userToken, _ := jwtManager.Generate(userID, iamDomain.RoleCustomer)

	// Skenario 1: Missing X-Idempotency-Key Header -> 400 Bad Request
	payload := map[string]interface{}{
		"ticket_category_id": catID.String(),
		"quantity":           2,
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/bookings", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+userToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request for missing idempotency key, got %d", rec.Code)
	}

	// Skenario 2: Valid Booking -> 201 Created
	req = httptest.NewRequest(http.MethodPost, "/api/v1/bookings", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+userToken)
	req.Header.Set("X-Idempotency-Key", "valid-idem-key-1")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()

	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d: %s", rec.Code, rec.Body.String())
	}

	var res struct {
		Data struct {
			BookingCode string `json:"booking_code"`
			PaymentURL  string `json:"payment_url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	bookingCode := res.Data.BookingCode
	if bookingCode == "" {
		t.Fatal("expected non-empty booking code")
	}

	// Skenario 3: Sold Out (Requesting remaining 4 tickets when only 3 left)
	repo.stock[catID] = 1 // set remaining stock to 1
	soldOutReq := httptest.NewRequest(http.MethodPost, "/api/v1/bookings", bytes.NewReader(body))
	soldOutReq.Header.Set("Authorization", "Bearer "+userToken)
	soldOutReq.Header.Set("X-Idempotency-Key", "valid-idem-key-2")
	soldOutReq.Header.Set("Content-Type", "application/json")
	soldOutRec := httptest.NewRecorder()

	router.ServeHTTP(soldOutRec, soldOutReq)
	if soldOutRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 Unprocessable Entity on sold out, got %d", soldOutRec.Code)
	}

	// Skenario 4: GET /api/v1/bookings/{code} by Owner -> 200 OK
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/bookings/"+bookingCode, nil)
	getReq.Header.Set("Authorization", "Bearer "+userToken)
	getRec := httptest.NewRecorder()

	router.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for owner, got %d", getRec.Code)
	}

	// Skenario 5: GET /api/v1/bookings/{code} by Another CUSTOMER -> 403 Forbidden
	otherUserToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleCustomer)
	otherReq := httptest.NewRequest(http.MethodGet, "/api/v1/bookings/"+bookingCode, nil)
	otherReq.Header.Set("Authorization", "Bearer "+otherUserToken)
	otherRec := httptest.NewRecorder()

	router.ServeHTTP(otherRec, otherReq)
	if otherRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for non-owner, got %d", otherRec.Code)
	}
}
