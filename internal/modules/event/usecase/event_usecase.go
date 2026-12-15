package usecase

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/event/domain"
	venueDomain "ticket-booking-go/internal/modules/venue/domain"
)

type CreateCategoryDTO struct {
	Name          string  `json:"name" validate:"required,min=2,max=100"`
	Price         float64 `json:"price" validate:"required,gte=0"`
	TotalQuantity int32   `json:"total_quantity" validate:"required,gt=0"`
}

type CreateEventCommand struct {
	VenueID     uuid.UUID           `json:"venue_id" validate:"required"`
	Title       string              `json:"title" validate:"required,min=3,max=255"`
	Description *string             `json:"description,omitempty"`
	StartTime   time.Time           `json:"start_time" validate:"required"`
	EndTime     time.Time           `json:"end_time" validate:"required"`
	Categories  []CreateCategoryDTO `json:"categories" validate:"required,min=1,dive"`
}

type EventUsecase interface {
	CreateEvent(ctx context.Context, cmd CreateEventCommand) (*domain.Event, []*domain.TicketCategory, error)
	PublishEvent(ctx context.Context, id uuid.UUID) (*domain.Event, error)
	ListPublishedEvents(ctx context.Context) ([]*domain.Event, error)
	GetEventDetail(ctx context.Context, id uuid.UUID) (*domain.EventDetail, error)
}

type eventUsecase struct {
	eventRepo domain.EventRepository
	venueRepo venueDomain.VenueRepository
	validator *validator.Validate
	cacheTTL  time.Duration
}

func NewEventUsecase(
	eventRepo domain.EventRepository,
	venueRepo venueDomain.VenueRepository,
	cacheTTL time.Duration,
) EventUsecase {
	if cacheTTL <= 0 {
		cacheTTL = 60 * time.Second
	}
	return &eventUsecase{
		eventRepo: eventRepo,
		venueRepo: venueRepo,
		validator: validator.New(),
		cacheTTL:  cacheTTL,
	}
}

func (u *eventUsecase) CreateEvent(
	ctx context.Context,
	cmd CreateEventCommand,
) (*domain.Event, []*domain.TicketCategory, error) {
	if err := u.validator.Struct(cmd); err != nil {
		return nil, nil, fmt.Errorf("validation error: %w", err)
	}

	if !cmd.EndTime.After(cmd.StartTime) {
		return nil, nil, domain.ErrInvalidEventTime
	}

	// Verify venue exists
	_, err := u.venueRepo.FindByID(ctx, cmd.VenueID)
	if err != nil {
		return nil, nil, err
	}

	slug := generateSlug(cmd.Title)

	event := &domain.Event{
		VenueID:     cmd.VenueID,
		Title:       cmd.Title,
		Slug:        slug,
		Description: cmd.Description,
		StartTime:   cmd.StartTime,
		EndTime:     cmd.EndTime,
		Status:      domain.StatusDraft,
	}

	categories := make([]*domain.TicketCategory, len(cmd.Categories))
	for i, c := range cmd.Categories {
		categories[i] = &domain.TicketCategory{
			Name:              c.Name,
			Price:             c.Price,
			TotalQuantity:     c.TotalQuantity,
			AvailableQuantity: c.TotalQuantity,
		}
	}

	return u.eventRepo.CreateEvent(ctx, event, categories)
}

func (u *eventUsecase) PublishEvent(ctx context.Context, id uuid.UUID) (*domain.Event, error) {
	event, err := u.eventRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	if event.Status == domain.StatusPublished {
		return event, nil
	}

	// Retrieve categories to warmup
	categories, err := u.eventRepo.FindCategoriesByEventID(ctx, id)
	if err != nil {
		return nil, err
	}

	// Update status in Postgres
	updatedEvent, err := u.eventRepo.UpdateStatus(ctx, id, domain.StatusPublished)
	if err != nil {
		return nil, err
	}

	// Warmup category stock in Redis: stock:category:{id}
	if err := u.eventRepo.WarmupStock(ctx, categories); err != nil {
		return nil, fmt.Errorf("failed to warmup stock in Redis: %w", err)
	}

	// Invalidate published events cache
	_ = u.eventRepo.InvalidateCachedEvents(ctx)

	return updatedEvent, nil
}

func (u *eventUsecase) ListPublishedEvents(ctx context.Context) ([]*domain.Event, error) {
	// Redis Cache-Aside (TTL 60s)
	cachedEvents, err := u.eventRepo.GetCachedPublishedEvents(ctx)
	if err == nil && cachedEvents != nil {
		return cachedEvents, nil
	}

	// Cache Miss: Query Database
	events, err := u.eventRepo.FindPublishedEvents(ctx)
	if err != nil {
		return nil, err
	}

	// Save to Redis Cache with TTL 60s
	_ = u.eventRepo.SetCachedPublishedEvents(ctx, events, u.cacheTTL)

	return events, nil
}

func (u *eventUsecase) GetEventDetail(ctx context.Context, id uuid.UUID) (*domain.EventDetail, error) {
	event, err := u.eventRepo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}

	venue, _ := u.venueRepo.FindByID(ctx, event.VenueID)
	categories, err := u.eventRepo.FindCategoriesByEventID(ctx, id)
	if err != nil {
		return nil, err
	}

	return &domain.EventDetail{
		Event:      event,
		Venue:      venue,
		Categories: categories,
	}, nil
}

var nonAlphanumericRegex = regexp.MustCompile(`[^a-z0-9]+`)

func generateSlug(title string) string {
	lower := strings.ToLower(strings.TrimSpace(title))
	slug := nonAlphanumericRegex.ReplaceAllString(lower, "-")
	slug = strings.Trim(slug, "-")
	return fmt.Sprintf("%s-%d", slug, time.Now().Unix())
}
