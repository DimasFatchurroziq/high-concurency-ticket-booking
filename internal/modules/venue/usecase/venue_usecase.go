package usecase

import (
	"context"
	"fmt"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/venue/domain"
)

type CreateVenueCommand struct {
	Name     string `json:"name" validate:"required,min=2,max=255"`
	Address  string `json:"address" validate:"required,min=5"`
	City     string `json:"city" validate:"required,min=2,max=100"`
	Capacity int32  `json:"capacity" validate:"required,gt=0"`
}

type VenueUsecase interface {
	CreateVenue(ctx context.Context, cmd CreateVenueCommand) (*domain.Venue, error)
	ListVenues(ctx context.Context) ([]*domain.Venue, error)
	GetVenueByID(ctx context.Context, id uuid.UUID) (*domain.Venue, error)
}

type venueUsecase struct {
	repo      domain.VenueRepository
	validator *validator.Validate
}

func NewVenueUsecase(repo domain.VenueRepository) VenueUsecase {
	return &venueUsecase{
		repo:      repo,
		validator: validator.New(),
	}
}

func (u *venueUsecase) CreateVenue(ctx context.Context, cmd CreateVenueCommand) (*domain.Venue, error) {
	if err := u.validator.Struct(cmd); err != nil {
		return nil, fmt.Errorf("validation error: %w", err)
	}

	venue := &domain.Venue{
		Name:     cmd.Name,
		Address:  cmd.Address,
		City:     cmd.City,
		Capacity: cmd.Capacity,
	}

	return u.repo.Create(ctx, venue)
}

func (u *venueUsecase) ListVenues(ctx context.Context) ([]*domain.Venue, error) {
	return u.repo.FindAll(ctx)
}

func (u *venueUsecase) GetVenueByID(ctx context.Context, id uuid.UUID) (*domain.Venue, error) {
	return u.repo.FindByID(ctx, id)
}
