package usecase_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/event/domain"
	"ticket-booking-go/internal/modules/event/usecase"
	venueDomain "ticket-booking-go/internal/modules/venue/domain"
)

type mockEventRepo struct {
	events        map[uuid.UUID]*domain.Event
	categories    map[uuid.UUID][]*domain.TicketCategory
	redisStock    map[string]int64
	redisCache    []*domain.Event
	cacheHitCount int
}

func newMockEventRepo() *mockEventRepo {
	return &mockEventRepo{
		events:     make(map[uuid.UUID]*domain.Event),
		categories: make(map[uuid.UUID][]*domain.TicketCategory),
		redisStock: make(map[string]int64),
	}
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
		c.CreatedAt = time.Now()
		c.UpdatedAt = time.Now()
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
	for _, ev := range m.events {
		if ev.Slug == slug {
			return ev, nil
		}
	}
	return nil, domain.ErrEventNotFound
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
	ev.UpdatedAt = time.Now()
	return ev, nil
}

func (m *mockEventRepo) FindCategoriesByEventID(ctx context.Context, eventID uuid.UUID) ([]*domain.TicketCategory, error) {
	cats, ok := m.categories[eventID]
	if !ok {
		return nil, nil
	}
	return cats, nil
}

func (m *mockEventRepo) WarmupStock(ctx context.Context, categories []*domain.TicketCategory) error {
	for _, cat := range categories {
		key := "stock:category:" + cat.ID.String()
		m.redisStock[key] = int64(cat.AvailableQuantity)
	}
	return nil
}

func (m *mockEventRepo) GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error) {
	key := "stock:category:" + categoryID.String()
	val, ok := m.redisStock[key]
	if !ok {
		return -1, nil
	}
	return val, nil
}

func (m *mockEventRepo) GetCachedPublishedEvents(ctx context.Context) ([]*domain.Event, error) {
	if m.redisCache != nil {
		m.cacheHitCount++
		return m.redisCache, nil
	}
	return nil, nil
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

func TestEventUsecase_CreateAndPublish_WithStockWarmup(t *testing.T) {
	eventRepo := newMockEventRepo()
	venueID := uuid.New()
	venueRepo := &mockVenueLookup{venues: map[uuid.UUID]*venueDomain.Venue{
		venueID: {ID: venueID, Name: "Stadium"},
	}}
	uc := usecase.NewEventUsecase(eventRepo, venueRepo, 60*time.Second)
	ctx := context.Background()

	// 1. Create Event (DRAFT)
	now := time.Now()
	cmd := usecase.CreateEventCommand{
		VenueID:   venueID,
		Title:     "Coldplay Live 2026",
		StartTime: now.Add(24 * time.Hour),
		EndTime:   now.Add(28 * time.Hour),
		Categories: []usecase.CreateCategoryDTO{
			{Name: "VIP", Price: 5000000, TotalQuantity: 100},
			{Name: "CAT 1", Price: 2500000, TotalQuantity: 500},
		},
	}

	event, categories, err := uc.CreateEvent(ctx, cmd)
	if err != nil {
		t.Fatalf("unexpected error creating event: %v", err)
	}

	if event.Status != domain.StatusDraft {
		t.Errorf("expected DRAFT status, got %s", event.Status)
	}
	if len(categories) != 2 {
		t.Fatalf("expected 2 categories, got %d", len(categories))
	}

	// 2. Publish Event
	published, err := uc.PublishEvent(ctx, event.ID)
	if err != nil {
		t.Fatalf("unexpected error publishing event: %v", err)
	}

	if published.Status != domain.StatusPublished {
		t.Errorf("expected PUBLISHED status, got %s", published.Status)
	}

	// 3. DoD Verification: Key stock:category:{id} muncul di Redis setelah publish
	for _, cat := range categories {
		stock, err := eventRepo.GetStock(ctx, cat.ID)
		if err != nil {
			t.Fatalf("failed to get stock for category %v: %v", cat.ID, err)
		}
		if stock != int64(cat.TotalQuantity) {
			t.Errorf("expected stock %d for category %s, got %d", cat.TotalQuantity, cat.Name, stock)
		}
	}
}

func TestEventUsecase_CacheAside(t *testing.T) {
	eventRepo := newMockEventRepo()
	venueID := uuid.New()
	venueRepo := &mockVenueLookup{venues: map[uuid.UUID]*venueDomain.Venue{
		venueID: {ID: venueID, Name: "Stadium"},
	}}
	uc := usecase.NewEventUsecase(eventRepo, venueRepo, 60*time.Second)
	ctx := context.Background()

	// Setup published event
	now := time.Now()
	ev, _, _ := uc.CreateEvent(ctx, usecase.CreateEventCommand{
		VenueID:   venueID,
		Title:     "Jazz Festival",
		StartTime: now.Add(10 * time.Hour),
		EndTime:   now.Add(14 * time.Hour),
		Categories: []usecase.CreateCategoryDTO{
			{Name: "General", Price: 100000, TotalQuantity: 200},
		},
	})
	_, _ = uc.PublishEvent(ctx, ev.ID)

	// Call 1: Cache Miss -> Fetches DB and sets Cache
	list1, err := uc.ListPublishedEvents(ctx)
	if err != nil {
		t.Fatalf("unexpected error on call 1: %v", err)
	}
	if len(list1) != 1 {
		t.Errorf("expected 1 event, got %d", len(list1))
	}
	if eventRepo.cacheHitCount != 0 {
		t.Errorf("expected 0 cache hits on first call, got %d", eventRepo.cacheHitCount)
	}

	// Call 2: Cache Hit -> Served directly from Redis Cache
	list2, err := uc.ListPublishedEvents(ctx)
	if err != nil {
		t.Fatalf("unexpected error on call 2: %v", err)
	}
	if len(list2) != 1 {
		t.Errorf("expected 1 event, got %d", len(list2))
	}
	if eventRepo.cacheHitCount != 1 {
		t.Errorf("expected 1 cache hit on second call, got %d", eventRepo.cacheHitCount)
	}
}
