package domain

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

type Venue struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Address   string    `json:"address"`
	City      string    `json:"city"`
	Capacity  int32     `json:"capacity"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

var (
	ErrVenueNotFound   = errors.New("venue not found")
	ErrInvalidCapacity = errors.New("capacity must be greater than zero")
)

type VenueRepository interface {
	Create(ctx context.Context, venue *Venue) (*Venue, error)
	FindByID(ctx context.Context, id uuid.UUID) (*Venue, error)
	FindAll(ctx context.Context) ([]*Venue, error)
}
