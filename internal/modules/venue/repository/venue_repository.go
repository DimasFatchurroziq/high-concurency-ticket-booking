package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"ticket-booking-go/internal/modules/venue/domain"
	"ticket-booking-go/internal/platform/database/sqlc"
)

type VenueRepository struct {
	queries *sqlc.Queries
}

func NewVenueRepository(queries *sqlc.Queries) *VenueRepository {
	return &VenueRepository{queries: queries}
}

func ToDomainVenue(v sqlc.Venue) *domain.Venue {
	return &domain.Venue{
		ID:        v.ID,
		Name:      v.Name,
		Address:   v.Address,
		City:      v.City,
		Capacity:  v.Capacity,
		CreatedAt: v.CreatedAt.Time,
		UpdatedAt: v.UpdatedAt.Time,
	}
}

func (r *VenueRepository) Create(ctx context.Context, v *domain.Venue) (*domain.Venue, error) {
	params := sqlc.CreateVenueParams{
		Name:     v.Name,
		Address:  v.Address,
		City:     v.City,
		Capacity: v.Capacity,
	}

	created, err := r.queries.CreateVenue(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to create venue: %w", err)
	}

	return ToDomainVenue(created), nil
}

func (r *VenueRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.Venue, error) {
	v, err := r.queries.GetVenueByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrVenueNotFound
		}
		return nil, fmt.Errorf("failed to get venue: %w", err)
	}

	return ToDomainVenue(v), nil
}

func (r *VenueRepository) FindAll(ctx context.Context) ([]*domain.Venue, error) {
	venues, err := r.queries.ListVenues(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to list venues: %w", err)
	}

	result := make([]*domain.Venue, len(venues))
	for i, v := range venues {
		result[i] = ToDomainVenue(v)
	}

	return result, nil
}
