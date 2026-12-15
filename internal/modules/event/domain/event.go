package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	venueDomain "ticket-booking-go/internal/modules/venue/domain"
)

type EventStatus string

const (
	StatusDraft     EventStatus = "DRAFT"
	StatusPublished EventStatus = "PUBLISHED"
	StatusCompleted EventStatus = "COMPLETED"
	StatusCancelled EventStatus = "CANCELLED"
)

type Event struct {
	ID          uuid.UUID   `json:"id"`
	VenueID     uuid.UUID   `json:"venue_id"`
	Title       string      `json:"title"`
	Slug        string      `json:"slug"`
	Description *string     `json:"description,omitempty"`
	StartTime   time.Time   `json:"start_time"`
	EndTime     time.Time   `json:"end_time"`
	Status      EventStatus `json:"status"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

type TicketCategory struct {
	ID                uuid.UUID `json:"id"`
	EventID           uuid.UUID `json:"event_id"`
	Name              string    `json:"name"`
	Price             float64   `json:"price"`
	TotalQuantity     int32     `json:"total_quantity"`
	AvailableQuantity int32     `json:"available_quantity"`
	Version           int32     `json:"version"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type EventDetail struct {
	Event      *Event                 `json:"event"`
	Venue      *venueDomain.Venue     `json:"venue,omitempty"`
	Categories []*TicketCategory      `json:"categories"`
}

var (
	ErrEventNotFound         = errors.New("event not found")
	ErrEventAlreadyPublished = errors.New("event is already published")
	ErrInvalidEventTime      = errors.New("end time must be after start time")
	ErrNoCategoriesProvided  = errors.New("at least one ticket category is required")
)

type EventRepository interface {
	CreateEvent(ctx context.Context, event *Event, categories []*TicketCategory) (*Event, []*TicketCategory, error)
	FindByID(ctx context.Context, id uuid.UUID) (*Event, error)
	FindBySlug(ctx context.Context, slug string) (*Event, error)
	FindPublishedEvents(ctx context.Context) ([]*Event, error)
	UpdateStatus(ctx context.Context, id uuid.UUID, status EventStatus) (*Event, error)
	FindCategoriesByEventID(ctx context.Context, eventID uuid.UUID) ([]*TicketCategory, error)

	// Redis Stock Warmup & Cache
	WarmupStock(ctx context.Context, categories []*TicketCategory) error
	GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error)
	GetCachedPublishedEvents(ctx context.Context) ([]*Event, error)
	SetCachedPublishedEvents(ctx context.Context, events []*Event, ttl time.Duration) error
	InvalidateCachedEvents(ctx context.Context) error
}
