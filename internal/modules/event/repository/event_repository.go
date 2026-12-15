package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"

	"ticket-booking-go/internal/modules/event/domain"
	"ticket-booking-go/internal/platform/database"
	"ticket-booking-go/internal/platform/database/sqlc"
)

const publishedEventsCacheKey = "events:published"

type EventRepository struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
	redis   *redis.Client
}

func NewEventRepository(pool *pgxpool.Pool, queries *sqlc.Queries, redisClient *redis.Client) *EventRepository {
	return &EventRepository{
		pool:    pool,
		queries: queries,
		redis:   redisClient,
	}
}

func ToDomainEvent(e sqlc.Event) *domain.Event {
	var desc *string
	if e.Description.Valid {
		desc = &e.Description.String
	}

	return &domain.Event{
		ID:          e.ID,
		VenueID:     e.VenueID,
		Title:       e.Title,
		Slug:        e.Slug,
		Description: desc,
		StartTime:   e.StartTime.Time,
		EndTime:     e.EndTime.Time,
		Status:      domain.EventStatus(e.Status),
		CreatedAt:   e.CreatedAt.Time,
		UpdatedAt:   e.UpdatedAt.Time,
	}
}

func ToDomainTicketCategory(c sqlc.TicketCategory) *domain.TicketCategory {
	fPrice, _ := c.Price.Float64Value()
	return &domain.TicketCategory{
		ID:                c.ID,
		EventID:           c.EventID,
		Name:              c.Name,
		Price:             fPrice.Float64,
		TotalQuantity:     c.TotalQuantity,
		AvailableQuantity: c.AvailableQuantity,
		Version:           c.Version,
		CreatedAt:         c.CreatedAt.Time,
		UpdatedAt:         c.UpdatedAt.Time,
	}
}

func (r *EventRepository) CreateEvent(
	ctx context.Context,
	event *domain.Event,
	categories []*domain.TicketCategory,
) (*domain.Event, []*domain.TicketCategory, error) {
	var createdEvent *domain.Event
	var createdCategories []*domain.TicketCategory

	err := database.ExecTx(ctx, r.pool, func(tx pgx.Tx) error {
		qtx := r.queries.WithTx(tx)

		var descText pgtype.Text
		if event.Description != nil {
			descText = pgtype.Text{String: *event.Description, Valid: true}
		}

		ev, err := qtx.CreateEvent(ctx, sqlc.CreateEventParams{
			VenueID:     event.VenueID,
			Title:       event.Title,
			Slug:        event.Slug,
			Description: descText,
			StartTime:   pgtype.Timestamptz{Time: event.StartTime, Valid: true},
			EndTime:     pgtype.Timestamptz{Time: event.EndTime, Valid: true},
			Status:      sqlc.EventStatus(event.Status),
		})
		if err != nil {
			return fmt.Errorf("failed to insert event: %w", err)
		}
		createdEvent = ToDomainEvent(ev)

		for _, cat := range categories {
			var priceNumeric pgtype.Numeric
			_ = priceNumeric.Scan(fmt.Sprintf("%.2f", cat.Price))

			c, err := qtx.CreateTicketCategory(ctx, sqlc.CreateTicketCategoryParams{
				EventID:           createdEvent.ID,
				Name:              cat.Name,
				Price:             priceNumeric,
				TotalQuantity:     cat.TotalQuantity,
				AvailableQuantity: cat.TotalQuantity,
			})
			if err != nil {
				return fmt.Errorf("failed to insert ticket category: %w", err)
			}
			createdCategories = append(createdCategories, ToDomainTicketCategory(c))
		}

		return nil
	})

	if err != nil {
		return nil, nil, err
	}

	return createdEvent, createdCategories, nil
}

func (r *EventRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.Event, error) {
	ev, err := r.queries.GetEventByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrEventNotFound
		}
		return nil, fmt.Errorf("failed to get event by id: %w", err)
	}

	return ToDomainEvent(ev), nil
}

func (r *EventRepository) FindBySlug(ctx context.Context, slug string) (*domain.Event, error) {
	ev, err := r.queries.GetEventBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrEventNotFound
		}
		return nil, fmt.Errorf("failed to get event by slug: %w", err)
	}

	return ToDomainEvent(ev), nil
}

func (r *EventRepository) FindPublishedEvents(ctx context.Context) ([]*domain.Event, error) {
	events, err := r.queries.ListPublishedEvents(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list published events: %w", err)
	}

	result := make([]*domain.Event, len(events))
	for i, ev := range events {
		result[i] = ToDomainEvent(ev)
	}
	return result, nil
}

func (r *EventRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status domain.EventStatus) (*domain.Event, error) {
	ev, err := r.queries.UpdateEventStatus(ctx, sqlc.UpdateEventStatusParams{
		ID:     id,
		Status: sqlc.EventStatus(status),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrEventNotFound
		}
		return nil, fmt.Errorf("failed to update event status: %w", err)
	}

	return ToDomainEvent(ev), nil
}

func (r *EventRepository) FindCategoriesByEventID(ctx context.Context, eventID uuid.UUID) ([]*domain.TicketCategory, error) {
	categories, err := r.queries.ListTicketCategoriesByEventID(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("failed to list ticket categories: %w", err)
	}

	result := make([]*domain.TicketCategory, len(categories))
	for i, c := range categories {
		result[i] = ToDomainTicketCategory(c)
	}
	return result, nil
}

// WarmupStock stores ticket category available quantities into Redis with key stock:category:{id}.
func (r *EventRepository) WarmupStock(ctx context.Context, categories []*domain.TicketCategory) error {
	if len(categories) == 0 {
		return nil
	}

	pipe := r.redis.Pipeline()
	for _, cat := range categories {
		key := fmt.Sprintf("stock:category:%s", cat.ID.String())
		pipe.Set(ctx, key, cat.AvailableQuantity, 0)
	}

	_, err := pipe.Exec(ctx)
	return err
}

func (r *EventRepository) GetStock(ctx context.Context, categoryID uuid.UUID) (int64, error) {
	key := fmt.Sprintf("stock:category:%s", categoryID.String())
	val, err := r.redis.Get(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(val, 10, 64)
}

func (r *EventRepository) GetCachedPublishedEvents(ctx context.Context) ([]*domain.Event, error) {
	data, err := r.redis.Get(ctx, publishedEventsCacheKey).Bytes()
	if err != nil {
		return nil, err
	}

	var events []*domain.Event
	if err := json.Unmarshal(data, &events); err != nil {
		return nil, err
	}
	return events, nil
}

func (r *EventRepository) SetCachedPublishedEvents(ctx context.Context, events []*domain.Event, ttl time.Duration) error {
	data, err := json.Marshal(events)
	if err != nil {
		return err
	}
	return r.redis.Set(ctx, publishedEventsCacheKey, data, ttl).Err()
}

func (r *EventRepository) InvalidateCachedEvents(ctx context.Context) error {
	return r.redis.Del(ctx, publishedEventsCacheKey).Err()
}
