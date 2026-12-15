package usecase_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/modules/iam/usecase"
	"ticket-booking-go/internal/platform/security"
)

type mockUserRepository struct {
	users         map[string]*domain.User
	usersByID     map[uuid.UUID]*domain.User
	refreshTokens map[uuid.UUID]string
}

func newMockUserRepository() *mockUserRepository {
	return &mockUserRepository{
		users:         make(map[string]*domain.User),
		usersByID:     make(map[uuid.UUID]*domain.User),
		refreshTokens: make(map[uuid.UUID]string),
	}
}

func (m *mockUserRepository) Create(ctx context.Context, u *domain.User) (*domain.User, error) {
	if _, exists := m.users[u.Email]; exists {
		return nil, domain.ErrEmailAlreadyExists
	}
	u.ID = uuid.New()
	u.CreatedAt = time.Now()
	u.UpdatedAt = time.Now()
	m.users[u.Email] = u
	m.usersByID[u.ID] = u
	return u, nil
}

func (m *mockUserRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	u, exists := m.usersByID[id]
	if !exists {
		return nil, domain.ErrUserNotFound
	}
	return u, nil
}

func (m *mockUserRepository) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	u, exists := m.users[email]
	if !exists {
		return nil, domain.ErrUserNotFound
	}
	return u, nil
}

func (m *mockUserRepository) SaveRefreshToken(ctx context.Context, userID uuid.UUID, token string, ttl time.Duration) error {
	m.refreshTokens[userID] = token
	return nil
}

func (m *mockUserRepository) GetRefreshToken(ctx context.Context, userID uuid.UUID) (string, error) {
	t, exists := m.refreshTokens[userID]
	if !exists {
		return "", domain.ErrUnauthorized
	}
	return t, nil
}

func (m *mockUserRepository) DeleteRefreshToken(ctx context.Context, userID uuid.UUID) error {
	delete(m.refreshTokens, userID)
	return nil
}

func TestIAMUsecase_Register(t *testing.T) {
	repo := newMockUserRepository()
	hasher := security.NewBcryptHasher()
	jwtManager := security.NewJWTManager("test-secret-at-least-32-chars-long-1234", 1*time.Hour)
	uc := usecase.NewIAMUsecase(repo, hasher, jwtManager, 7*24*time.Hour)

	ctx := context.Background()

	// Skenario 1: Registrasi sukses (default role CUSTOMER)
	cmd := usecase.RegisterCommand{
		Email:    "alice@example.com",
		Password: "Password123!",
		FullName: "Alice Wonderland",
	}

	result, err := uc.Register(ctx, cmd)
	if err != nil {
		t.Fatalf("unexpected error registering user: %v", err)
	}

	if result.User.Email != cmd.Email {
		t.Errorf("expected email %s, got %s", cmd.Email, result.User.Email)
	}
	if result.User.Role != domain.RoleCustomer {
		t.Errorf("expected default role CUSTOMER, got %s", result.User.Role)
	}
	if result.AccessToken == "" {
		t.Error("expected non-empty access token")
	}
	if result.RefreshToken == "" {
		t.Error("expected non-empty refresh token")
	}

	// Skenario 2: Registrasi duplicate email -> ErrEmailAlreadyExists
	_, err = uc.Register(ctx, cmd)
	if err != domain.ErrEmailAlreadyExists {
		t.Errorf("expected ErrEmailAlreadyExists, got %v", err)
	}

	// Skenario 3: Password terlalu pendek (<8 chars)
	invalidCmd := usecase.RegisterCommand{
		Email:    "bob@example.com",
		Password: "short",
		FullName: "Bob Builder",
	}
	_, err = uc.Register(ctx, invalidCmd)
	if err == nil {
		t.Error("expected validation error for short password, got nil")
	}
}

func TestIAMUsecase_Login(t *testing.T) {
	repo := newMockUserRepository()
	hasher := security.NewBcryptHasher()
	jwtManager := security.NewJWTManager("test-secret-at-least-32-chars-long-1234", 1*time.Hour)
	uc := usecase.NewIAMUsecase(repo, hasher, jwtManager, 7*24*time.Hour)

	ctx := context.Background()

	regCmd := usecase.RegisterCommand{
		Email:    "charlie@example.com",
		Password: "CorrectPassword123",
		FullName: "Charlie Brown",
	}
	_, err := uc.Register(ctx, regCmd)
	if err != nil {
		t.Fatalf("failed to register setup user: %v", err)
	}

	// Skenario 1: Login sukses
	loginResult, err := uc.Login(ctx, usecase.LoginCommand{
		Email:    "charlie@example.com",
		Password: "CorrectPassword123",
	})
	if err != nil {
		t.Fatalf("unexpected login error: %v", err)
	}
	if loginResult.AccessToken == "" {
		t.Error("expected non-empty access token on login")
	}

	// Skenario 2: Password salah -> ErrInvalidCredentials
	_, err = uc.Login(ctx, usecase.LoginCommand{
		Email:    "charlie@example.com",
		Password: "WrongPassword",
	})
	if err != domain.ErrInvalidCredentials {
		t.Errorf("expected ErrInvalidCredentials, got %v", err)
	}

	// Skenario 3: Email tidak terdaftar -> ErrInvalidCredentials
	_, err = uc.Login(ctx, usecase.LoginCommand{
		Email:    "nonexistent@example.com",
		Password: "SomePassword123",
	})
	if err != domain.ErrInvalidCredentials {
		t.Errorf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestIAMUsecase_GetMe(t *testing.T) {
	repo := newMockUserRepository()
	hasher := security.NewBcryptHasher()
	jwtManager := security.NewJWTManager("test-secret-at-least-32-chars-long-1234", 1*time.Hour)
	uc := usecase.NewIAMUsecase(repo, hasher, jwtManager, 7*24*time.Hour)

	ctx := context.Background()

	regResult, err := uc.Register(ctx, usecase.RegisterCommand{
		Email:    "dave@example.com",
		Password: "Password123!",
		FullName: "Dave Developer",
	})
	if err != nil {
		t.Fatalf("failed to register user: %v", err)
	}

	// Skenario 1: GetMe mengembalikan profil lengkap dan Role TIDAK KOSONG
	meResult, err := uc.GetMe(ctx, regResult.User.ID)
	if err != nil {
		t.Fatalf("unexpected error on GetMe: %v", err)
	}
	if meResult.User.Role == "" {
		t.Error("expected non-empty role in GetMe response")
	}
	if meResult.User.Role != domain.RoleCustomer {
		t.Errorf("expected role CUSTOMER, got %s", meResult.User.Role)
	}

	// Skenario 2: User tidak ditemukan
	_, err = uc.GetMe(ctx, uuid.New())
	if err != domain.ErrUserNotFound {
		t.Errorf("expected ErrUserNotFound, got %v", err)
	}
}
