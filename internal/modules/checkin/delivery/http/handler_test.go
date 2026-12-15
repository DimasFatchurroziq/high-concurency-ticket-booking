package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	checkinHttp "ticket-booking-go/internal/modules/checkin/delivery/http"
	"ticket-booking-go/internal/modules/checkin/domain"
	"ticket-booking-go/internal/modules/checkin/usecase"
	iamDomain "ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/security"
)

type mockHTTPCheckInRepo struct {
	mu      sync.Mutex
	tickets map[string]*domain.Ticket
}

func (r *mockHTTPCheckInRepo) AtomicCheckIn(ctx context.Context, ticketCode string, staffID uuid.UUID) (*domain.Ticket, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	tk, ok := r.tickets[ticketCode]
	if !ok {
		return nil, domain.ErrTicketNotFound
	}
	if tk.Status == domain.TicketStatusUsed {
		return nil, domain.ErrTicketAlreadyUsed
	}
	if tk.Status == domain.TicketStatusRevoked {
		return nil, domain.ErrTicketRevoked
	}

	now := time.Now().UTC()
	tk.Status = domain.TicketStatusUsed
	tk.CheckedInAt = &now
	tk.CheckedInBy = &staffID
	copyTk := *tk
	return &copyTk, nil
}

func (r *mockHTTPCheckInRepo) FindByCode(ctx context.Context, ticketCode string) (*domain.Ticket, error) {
	return nil, nil
}

func (r *mockHTTPCheckInRepo) FindByBookingID(ctx context.Context, bookingID uuid.UUID) ([]*domain.Ticket, error) {
	return nil, nil
}

func setupCheckInTestServer() (http.Handler, *security.JWTManager, *mockHTTPCheckInRepo) {
	repo := &mockHTTPCheckInRepo{
		tickets: make(map[string]*domain.Ticket),
	}
	uc := usecase.NewCheckInUsecase(repo)
	handler := checkinHttp.NewCheckInHandler(uc)

	jwtManager := security.NewJWTManager("test-jwt-secret-min-32-chars-long-security", 1*time.Hour)
	authMiddleware := middleware.IsAuthenticated(jwtManager)

	r := chi.NewRouter()
	checkinHttp.RegisterRoutes(r, handler, authMiddleware)
	return r, jwtManager, repo
}

func TestCheckInDelivery_RBACAndParallelScan(t *testing.T) {
	router, jwtManager, repo := setupCheckInTestServer()

	repo.tickets["TKT-GATE-001"] = &domain.Ticket{
		ID:         uuid.New(),
		BookingID:  uuid.New(),
		TicketCode: "TKT-GATE-001",
		Status:     domain.TicketStatusActive,
	}
	repo.tickets["TKT-ADMIN-001"] = &domain.Ticket{
		ID:         uuid.New(),
		BookingID:  uuid.New(),
		TicketCode: "TKT-ADMIN-001",
		Status:     domain.TicketStatusActive,
	}

	customerToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleCustomer)
	gateStaffToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleGateStaff)
	adminToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleAdmin)

	body, _ := json.Marshal(map[string]string{"ticket_code": "TKT-GATE-001"})

	// 1. CUSTOMER role -> 403 Forbidden
	reqCust := httptest.NewRequest(http.MethodPost, "/api/v1/checkin/scan", bytes.NewReader(body))
	reqCust.Header.Set("Authorization", "Bearer "+customerToken)
	reqCust.Header.Set("Content-Type", "application/json")
	recCust := httptest.NewRecorder()
	router.ServeHTTP(recCust, reqCust)
	if recCust.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for CUSTOMER role, got %d", recCust.Code)
	}

	// 2. Parallel double scan by GATE_STAFF -> exactly 1 returns 200 OK, 1 returns 409 Conflict
	var okCount int32
	var conflictCount int32
	var wg sync.WaitGroup
	gate := make(chan struct{})

	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate

			req := httptest.NewRequest(http.MethodPost, "/api/v1/checkin/scan", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+gateStaffToken)
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			switch rec.Code {
			case http.StatusOK:
				atomic.AddInt32(&okCount, 1)
			case http.StatusConflict:
				atomic.AddInt32(&conflictCount, 1)
			default:
				t.Errorf("unexpected status code %d: %s", rec.Code, rec.Body.String())
			}
		}()
	}

	close(gate)
	wg.Wait()

	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected 1 OK and 1 Conflict on parallel scan, got OK=%d Conflict=%d", okCount, conflictCount)
	}

	// 3. ADMIN role can scan -> 200 OK
	adminBody, _ := json.Marshal(map[string]string{"ticket_code": "TKT-ADMIN-001"})
	reqAdmin := httptest.NewRequest(http.MethodPost, "/api/v1/checkin/scan", bytes.NewReader(adminBody))
	reqAdmin.Header.Set("Authorization", "Bearer "+adminToken)
	reqAdmin.Header.Set("Content-Type", "application/json")
	recAdmin := httptest.NewRecorder()
	router.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for ADMIN scan, got %d", recAdmin.Code)
	}
}
