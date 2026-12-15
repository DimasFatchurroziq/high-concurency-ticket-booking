package usecase_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"ticket-booking-go/internal/modules/venue/domain"
	"ticket-booking-go/internal/modules/venue/usecase"
)

type mockVenueRepo struct {
	venues map[uuid.UUID]*domain.Venue
}

func newMockVenueRepo() *mockVenueRepo {
	return &mockVenueRepo{venues: make(map[uuid.UUID]*domain.Venue)}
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

func TestVenueUsecase_CreateVenue(t *testing.T) {
	repo := newMockVenueRepo()
	uc := usecase.NewVenueUsecase(repo)
	ctx := context.Background()

	// Skenario 1: Valid
	cmd := usecase.CreateVenueCommand{
		Name:     "Stadion Utama GBK",
		Address:  "Jl. Pintu Satu Senayan",
		City:     "Jakarta Pusat",
		Capacity: 78000,
	}

	venue, err := uc.CreateVenue(ctx, cmd)
	if err != nil {
		t.Fatalf("unexpected error creating venue: %v", err)
	}

	if venue.ID == uuid.Nil {
		t.Error("expected non-nil venue ID")
	}
	if venue.Name != cmd.Name {
		t.Errorf("expected venue name %s, got %s", cmd.Name, venue.Name)
	}

	// Skenario 2: Invalid Capacity (<= 0)
	invalidCmd := usecase.CreateVenueCommand{
		Name:     "Kapasitas Negatif",
		Address:  "Alamat",
		City:     "Kota",
		Capacity: 0,
	}
	_, err = uc.CreateVenue(ctx, invalidCmd)
	if err == nil {
		t.Error("expected error for capacity 0, got nil")
	}
}

func TestVenueUsecase_ListAndGetByID(t *testing.T) {
	repo := newMockVenueRepo()
	uc := usecase.NewVenueUsecase(repo)
	ctx := context.Background()

	v, _ := uc.CreateVenue(ctx, usecase.CreateVenueCommand{
		Name:     "Arena 1",
		Address:  "Alamat 1",
		City:     "Jakarta",
		Capacity: 1000,
	})

	// Get by ID
	found, err := uc.GetVenueByID(ctx, v.ID)
	if err != nil {
		t.Fatalf("unexpected error getting venue: %v", err)
	}
	if found.ID != v.ID {
		t.Errorf("expected ID %v, got %v", v.ID, found.ID)
	}

	// List
	list, err := uc.ListVenues(ctx)
	if err != nil {
		t.Fatalf("unexpected error listing venues: %v", err)
	}
	if len(list) != 1 {
		t.Errorf("expected 1 venue, got %d", len(list))
	}
}
