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

	iamDomain "ticket-booking-go/internal/modules/iam/domain"
	venueHttp "ticket-booking-go/internal/modules/venue/delivery/http"
	"ticket-booking-go/internal/modules/venue/domain"
	"ticket-booking-go/internal/modules/venue/usecase"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/security"
)

type mockVenueRepo struct {
	venues map[uuid.UUID]*domain.Venue
}

func (m *mockVenueRepo) Create(ctx context.Context, v *domain.Venue) (*domain.Venue, error) {
	v.ID = uuid.New()
	v.CreatedAt = time.Now()
	v.UpdatedAt = time.Now()
	m.venues[v.ID] = v
	return v, nil
}
func (m *mockVenueRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Venue, error) {
	v, ok := m.venues[id]
	if !ok {
		return nil, domain.ErrVenueNotFound
	}
	return v, nil
}
func (m *mockVenueRepo) FindAll(ctx context.Context) ([]*domain.Venue, error) {
	result := make([]*domain.Venue, 0, len(m.venues))
	for _, v := range m.venues {
		result = append(result, v)
	}
	return result, nil
}

func setupVenueTestServer() (http.Handler, *security.JWTManager) {
	repo := &mockVenueRepo{venues: make(map[uuid.UUID]*domain.Venue)}
	uc := usecase.NewVenueUsecase(repo)
	handler := venueHttp.NewVenueHandler(uc)

	jwtManager := security.NewJWTManager("test-jwt-secret-min-32-chars-long-security", 1*time.Hour)
	authMiddleware := middleware.IsAuthenticated(jwtManager)

	r := chi.NewRouter()
	venueHttp.RegisterRoutes(r, handler, authMiddleware)

	return r, jwtManager
}

func TestVenueDelivery_RBAC(t *testing.T) {
	router, jwtManager := setupVenueTestServer()

	payload := map[string]interface{}{
		"name":     "Tennis Indoor Senayan",
		"address":  "Gelora Bung Karno",
		"city":     "Jakarta Pusat",
		"capacity": 5000,
	}
	body, _ := json.Marshal(payload)

	// Skenario 1: User CUSTOMER mencoba POST /api/v1/venues -> Wajib 403 Forbidden
	customerToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleCustomer)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/venues", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+customerToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for CUSTOMER, got %d", rec.Code)
	}

	// Skenario 2: User ADMIN mencoba POST /api/v1/venues -> 201 Created
	adminToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleAdmin)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/venues", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for ADMIN, got %d: %s", rec.Code, rec.Body.String())
	}

	// Skenario 3: Public request GET /api/v1/venues -> 200 OK
	req = httptest.NewRequest(http.MethodGet, "/api/v1/venues", nil)
	rec = httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for public GET /venues, got %d", rec.Code)
	}
}
