package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	iamHttp "ticket-booking-go/internal/modules/iam/delivery/http"
	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/modules/iam/usecase"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
	"ticket-booking-go/internal/platform/security"
)

type mockRepo struct {
	users     map[string]*domain.User
	usersByID map[uuid.UUID]*domain.User
}

func (m *mockRepo) Create(ctx context.Context, u *domain.User) (*domain.User, error) {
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
func (m *mockRepo) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	u, ok := m.usersByID[id]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return u, nil
}
func (m *mockRepo) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	u, ok := m.users[email]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return u, nil
}
func (m *mockRepo) SaveRefreshToken(ctx context.Context, userID uuid.UUID, token string, ttl time.Duration) error {
	return nil
}
func (m *mockRepo) GetRefreshToken(ctx context.Context, userID uuid.UUID) (string, error) {
	return "mock-refresh", nil
}
func (m *mockRepo) DeleteRefreshToken(ctx context.Context, userID uuid.UUID) error {
	return nil
}

func setupTestServer() (http.Handler, *security.JWTManager, *mockRepo) {
	repo := &mockRepo{
		users:     make(map[string]*domain.User),
		usersByID: make(map[uuid.UUID]*domain.User),
	}
	hasher := security.NewBcryptHasher()
	jwtManager := security.NewJWTManager("test-jwt-secret-min-32-chars-long-security", 1*time.Hour)
	uc := usecase.NewIAMUsecase(repo, hasher, jwtManager, 24*time.Hour)
	handler := iamHttp.NewIAMHandler(uc)

	r := chi.NewRouter()
	authMiddleware := middleware.IsAuthenticated(jwtManager)
	iamHttp.RegisterRoutes(r, handler, authMiddleware)

	return r, jwtManager, repo
}

func TestIAMDelivery_RegisterEndpoint(t *testing.T) {
	router, _, _ := setupTestServer()

	payload := map[string]interface{}{
		"email":     "eve@example.com",
		"password":  "Secret123!",
		"full_name": "Eve Example",
	}
	body, _ := json.Marshal(payload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	// Contract: HTTP 201 Created
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected status 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var res response.Response
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Success {
		t.Error("expected response success to be true")
	}
}

func TestIAMDelivery_LoginAndGetMeEndpoints(t *testing.T) {
	router, _, repo := setupTestServer()

	// Register directly in mock repo
	hasher := security.NewBcryptHasher()
	hashed, _ := hasher.HashPassword("SecretPassword123")
	user := &domain.User{
		ID:           uuid.New(),
		Email:        "frank@example.com",
		PasswordHash: hashed,
		FullName:     "Frank Castle",
		Role:         domain.RoleAdmin,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	repo.users[user.Email] = user
	repo.usersByID[user.ID] = user

	// 1. Test POST /api/v1/auth/login (HTTP 200 OK)
	loginPayload := map[string]string{
		"email":    "frank@example.com",
		"password": "SecretPassword123",
	}
	body, _ := json.Marshal(loginPayload)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var loginEnvelope struct {
		Success bool                `json:"success"`
		Data    usecase.LoginResult `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &loginEnvelope)
	if loginEnvelope.Data.AccessToken == "" {
		t.Fatal("expected access token in login response")
	}

	// 2. Test GET /api/v1/users/me (HTTP 200 OK with Non-Empty Role)
	req = httptest.NewRequest(http.MethodGet, "/api/v1/users/me", nil)
	req.Header.Set("Authorization", "Bearer "+loginEnvelope.Data.AccessToken)
	rec = httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200 on /users/me, got %d: %s", rec.Code, rec.Body.String())
	}

	var meEnvelope struct {
		Success bool        `json:"success"`
		Data    domain.User `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &meEnvelope)

	// Verify GetMe returns non-empty Role
	if meEnvelope.Data.Role == "" {
		t.Error("expected non-empty Role in /users/me response")
	}
	if meEnvelope.Data.Role != domain.RoleAdmin {
		t.Errorf("expected Role ADMIN, got %s", meEnvelope.Data.Role)
	}
}
