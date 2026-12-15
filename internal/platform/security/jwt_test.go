package security_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/security"
)

func TestJWTManager_GenerateAndVerify_StrictRole(t *testing.T) {
	secret := "test-secret-key-that-is-at-least-32-characters-long"
	manager := security.NewJWTManager(secret, 1*time.Hour)

	userID := uuid.New()
	expectedRole := domain.RoleAdmin

	token, err := manager.Generate(userID, expectedRole)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	claims, err := manager.Verify(token)
	if err != nil {
		t.Fatalf("failed to verify token: %v", err)
	}

	if claims.UserID != userID {
		t.Errorf("expected UserID %v, got %v", userID, claims.UserID)
	}

	// Guardrail verification: Token must contain exact domain.UserRole, NOT email
	if claims.Role != expectedRole {
		t.Errorf("expected Role %v, got %v", expectedRole, claims.Role)
	}
	if claims.Role == "" {
		t.Error("claims.Role should not be empty")
	}
}

func TestJWTManager_ExpiredToken(t *testing.T) {
	secret := "test-secret-key-that-is-at-least-32-characters-long"
	manager := security.NewJWTManager(secret, -1*time.Hour)

	token, err := manager.Generate(uuid.New(), domain.RoleCustomer)
	if err != nil {
		t.Fatalf("failed to generate token: %v", err)
	}

	_, err = manager.Verify(token)
	if err == nil {
		t.Fatal("expected error for expired token, got nil")
	}
}
