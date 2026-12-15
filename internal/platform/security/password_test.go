package security_test

import (
	"testing"

	"ticket-booking-go/internal/platform/security"
)

func TestBcryptHasher(t *testing.T) {
	hasher := security.NewBcryptHasher()
	password := "SecureP@ssw0rd123"

	hash, err := hasher.HashPassword(password)
	if err != nil {
		t.Fatalf("failed to hash password: %v", err)
	}

	if hash == password {
		t.Error("hash should not match plain password")
	}

	if err := hasher.ComparePassword(hash, password); err != nil {
		t.Errorf("expected password match, got error: %v", err)
	}

	if err := hasher.ComparePassword(hash, "WrongPassword"); err == nil {
		t.Error("expected error for wrong password, got nil")
	}
}
