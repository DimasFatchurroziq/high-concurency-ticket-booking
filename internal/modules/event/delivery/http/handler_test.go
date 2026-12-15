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

	eventHttp "ticket-booking-go/internal/modules/event/delivery/http"
	"ticket-booking-go/internal/modules/event/domain"
	"ticket-booking-go/internal/modules/event/usecase"
	iamDomain "ticket-booking-go/internal/modules/iam/domain"
	venueDomain "ticket-booking-go/internal/modules/venue/domain"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/security"
)

type mockEventRepo struct {
	events     map[uuid.UUID]*domain.Event
	categories map[uuid.UUID][]*domain.TicketCategory
	redisStock map[string]int64
	redisCache []*domain.Event
}

func (m *mockEventRepo) CreateEvent(
	ctx context.Context,
	event *domain.Event,
	categories []*domain.TicketCategory,
) (*domain.Event, []*domain.TicketCategory, error) {
	event.ID = uuid.New()
	event.CreatedAt = time.Now()
	event.UpdatedAt = time.Now()
	m.events[event.ID] = event
	for _, c := range categories {
		c.ID = uuid.New()
		c.EventID = event.ID
	}
	m.categories[event.ID] = categories
	return event, categories, nil
}
func (m *mockEventRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.Event, error) {
	ev, ok := m.events[id]
	if !ok {
		return nil, domain.ErrEventNotFound
	}
	return ev, nil
}
func (m *mockEventRepo) FindBySlug(ctx context.Context, slug string) (*domain.Event, error) {
	return nil, nil
}
func (m *mockEventRepo) FindPublishedEvents(ctx context.Context) ([]*domain.Event, error) {
	var result []*domain.Event
	for _, ev := range m.events {
		if ev.Status == domain.StatusPublished {
			result = append(result, ev)
		}
	}
	return result, nil
}
func (m *mockEventRepo) UpdateStatus(ctx context.Context, id uuid.UUID, status domain.EventStatus) (*domain.Event, error) {
	ev, ok := m.events[id]
	if !ok {
		return nil, domain.ErrEventNotFound
	}
	ev.Status = status
	return ev, nil
}
func (m *mockEventRepo) FindCategoriesByEventID(ctx context.Context, eventID uuid.UUID) ([]*domain.TicketCategory, error) {
	return m.categories[eventID], nil
}
func (m *mockEventRepo) WarmupStock(ctx context.Context, categories []*domain.TicketCategory) error {
	for _, c := range categories {
		m.redisStock["stock:category:"+c.ID.String()] = int64(c.AvailableQuantity)
	}
	return nil
}
func (m *mockEventRepo) GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error) {
	return m.redisStock["stock:category:"+categoryID.String()], nil
}
func (m *mockEventRepo) GetCachedPublishedEvents(ctx context.Context) ([]*domain.Event, error) {
	return m.redisCache, nil
}
func (m *mockEventRepo) SetCachedPublishedEvents(ctx context.Context, events []*domain.Event, ttl time.Duration) error {
	m.redisCache = events
	return nil
}
func (m *mockEventRepo) InvalidateCachedEvents(ctx context.Context) error {
	m.redisCache = nil
	return nil
}

type mockVenueLookup struct {
	venues map[uuid.UUID]*venueDomain.Venue
}

func (m *mockVenueLookup) Create(ctx context.Context, venue *venueDomain.Venue) (*venueDomain.Venue, error) {
	return venue, nil
}
func (m *mockVenueLookup) FindByID(ctx context.Context, id uuid.UUID) (*venueDomain.Venue, error) {
	v, ok := m.venues[id]
	if !ok {
		return nil, venueDomain.ErrVenueNotFound
	}
	return v, nil
}
func (m *mockVenueLookup) FindAll(ctx context.Context) ([]*venueDomain.Venue, error) {
	return nil, nil
}

func setupEventTestServer() (http.Handler, *security.JWTManager, *mockEventRepo, uuid.UUID) {
	eventRepo := &mockEventRepo{
		events:     make(map[uuid.UUID]*domain.Event),
		categories: make(map[uuid.UUID][]*domain.TicketCategory),
		redisStock: make(map[string]int64),
	}
	venueID := uuid.New()
	venueRepo := &mockVenueLookup{venues: map[uuid.UUID]*venueDomain.Venue{
		venueID: {ID: venueID, Name: "Stadium"},
	}}
	uc := usecase.NewEventUsecase(eventRepo, venueRepo, 60*time.Second)
	handler := eventHttp.NewEventHandler(uc)

	jwtManager := security.NewJWTManager("test-jwt-secret-min-32-chars-long-security", 1*time.Hour)
	authMiddleware := middleware.IsAuthenticated(jwtManager)

	r := chi.NewRouter()
	eventHttp.RegisterRoutes(r, handler, authMiddleware)

	return r, jwtManager, eventRepo, venueID
}

func TestEventDelivery_RBAC(t *testing.T) {
	router, jwtManager, _, venueID := setupEventTestServer()

	now := time.Now()
	payload := map[string]interface{}{
		"venue_id":   venueID.String(),
		"title":      "Rock Concert",
		"start_time": now.Add(24 * time.Hour),
		"end_time":   now.Add(28 * time.Hour),
		"categories": []map[string]interface{}{
			{"name": "Festival", "price": 500000, "total_quantity": 1000},
		},
	}
	body, _ := json.Marshal(payload)

	// Skenario 1: User CUSTOMER mencoba POST /api/v1/events -> Wajib 403 Forbidden
	customerToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleCustomer)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+customerToken)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for CUSTOMER, got %d", rec.Code)
	}

	// Skenario 2: User ADMIN mencoba POST /api/v1/events -> 201 Created
	adminToken, _ := jwtManager.Generate(uuid.New(), iamDomain.RoleAdmin)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/events", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for ADMIN, got %d: %s", rec.Code, rec.Body.String())
	}

	var res struct {
		Data struct {
			Event domain.Event `json:"event"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	createdEventID := res.Data.Event.ID

	// Skenario 3: User CUSTOMER mencoba POST /api/v1/events/{id}/publish -> Wajib 403 Forbidden
	publishReq := httptest.NewRequest(http.MethodPost, "/api/v1/events/"+createdEventID.String()+"/publish", nil)
	publishReq.Header.Set("Authorization", "Bearer "+customerToken)
	publishRec := httptest.NewRecorder()

	router.ServeHTTP(publishRec, publishReq)

	if publishRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for CUSTOMER on publish, got %d", publishRec.Code)
	}

	// Skenario 4: User ADMIN mencoba POST /api/v1/events/{id}/publish -> 200 OK
	publishAdminReq := httptest.NewRequest(http.MethodPost, "/api/v1/events/"+createdEventID.String()+"/publish", nil)
	publishAdminReq.Header.Set("Authorization", "Bearer "+adminToken)
	publishAdminRec := httptest.NewRecorder()

	router.ServeHTTP(publishAdminRec, publishAdminReq)

	if publishAdminRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for ADMIN on publish, got %d: %s", publishAdminRec.Code, publishAdminRec.Body.String())
	}

	// Skenario 5: Public GET /api/v1/events -> 200 OK
	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	listRec := httptest.NewRecorder()

	router.ServeHTTP(listRec, listReq)

	if listRec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for public GET /events, got %d", listRec.Code)
	}
}
