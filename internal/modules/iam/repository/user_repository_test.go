package repository_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/modules/iam/repository"
	"ticket-booking-go/internal/platform/database/sqlc"
)

func TestToDomainUser_CompleteMapping(t *testing.T) {
	now := time.Now().UTC()
	userID := uuid.New()
	phone := "+628123456789"

	sqlcUser := sqlc.User{
		ID:           userID,
		Email:        "user@example.com",
		PasswordHash: "hashed_secret",
		FullName:     "John Doe",
		PhoneNumber:  pgtype.Text{String: phone, Valid: true},
		Role:         sqlc.UserRoleADMIN,
		CreatedAt:    pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:    pgtype.Timestamptz{Time: now, Valid: true},
	}

	domainUser := repository.ToDomainUser(sqlcUser)

	if domainUser == nil {
		t.Fatal("expected domainUser to not be nil")
	}

	// Guardrail 3: Verify complete mapping of all fields
	if domainUser.ID != userID {
		t.Errorf("expected ID %v, got %v", userID, domainUser.ID)
	}
	if domainUser.Email != "user@example.com" {
		t.Errorf("expected Email 'user@example.com', got %s", domainUser.Email)
	}
	if domainUser.PasswordHash != "hashed_secret" {
		t.Errorf("expected PasswordHash 'hashed_secret', got %s", domainUser.PasswordHash)
	}
	if domainUser.FullName != "John Doe" {
		t.Errorf("expected FullName 'John Doe', got %s", domainUser.FullName)
	}
	if domainUser.PhoneNumber == nil || *domainUser.PhoneNumber != phone {
		t.Errorf("expected PhoneNumber '%s', got %v", phone, domainUser.PhoneNumber)
	}
	if domainUser.Role != domain.RoleAdmin {
		t.Errorf("expected Role %v, got %v", domain.RoleAdmin, domainUser.Role)
	}
	if domainUser.Role == "" {
		t.Error("domainUser.Role must not be empty")
	}
	if !domainUser.CreatedAt.Equal(now) {
		t.Errorf("expected CreatedAt %v, got %v", now, domainUser.CreatedAt)
	}
	if !domainUser.UpdatedAt.Equal(now) {
		t.Errorf("expected UpdatedAt %v, got %v", now, domainUser.UpdatedAt)
	}
}
