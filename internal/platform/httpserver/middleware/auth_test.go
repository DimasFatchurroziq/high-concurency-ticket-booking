package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"ticket-booking-go/internal/modules/iam/domain"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
	"ticket-booking-go/internal/platform/security"
)

func TestIsAuthenticated_Middleware(t *testing.T) {
	jwtManager := security.NewJWTManager("test-secret-key-at-least-32-characters-long", 1*time.Hour)
	authMiddleware := middleware.IsAuthenticated(jwtManager)

	testHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		userID, ok := middleware.GetUserIDFromContext(r.Context())
		if !ok || userID == uuid.Nil {
			t.Error("expected valid userID in context")
		}
		role, ok := middleware.GetUserRoleFromContext(r.Context())
		if !ok || role == "" {
			t.Error("expected valid role in context")
		}
		response.Success(w, http.StatusOK, "OK", nil)
	})

	handler := authMiddleware(testHandler)

	// Test 1: Missing Authorization Header
	req := httptest.NewRequest(http.MethodGet, "/protected", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}

	// Test 2: Invalid Bearer Format
	req = httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Basic 123456")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", rec.Code)
	}

	// Test 3: Valid Token
	validToken, _ := jwtManager.Generate(uuid.New(), domain.RoleCustomer)
	req = httptest.NewRequest(http.MethodGet, "/protected", nil)
	req.Header.Set("Authorization", "Bearer "+validToken)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", rec.Code)
	}
}

func TestRequireRoles_Middleware(t *testing.T) {
	jwtManager := security.NewJWTManager("test-secret-key-at-least-32-characters-long", 1*time.Hour)
	authMiddleware := middleware.IsAuthenticated(jwtManager)
	adminOnlyMiddleware := middleware.RequireRoles(domain.RoleAdmin)

	targetHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Success(w, http.StatusOK, "Admin access granted", nil)
	})

	protectedHandler := authMiddleware(adminOnlyMiddleware(targetHandler))

	// Skenario 1: User dengan role CUSTOMER mencoba akses endpoint ADMIN -> Wajib 403 Forbidden
	customerToken, _ := jwtManager.Generate(uuid.New(), domain.RoleCustomer)
	req := httptest.NewRequest(http.MethodGet, "/admin/dashboard", nil)
	req.Header.Set("Authorization", "Bearer "+customerToken)
	rec := httptest.NewRecorder()
	protectedHandler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("expected 403 Forbidden for CUSTOMER role on ADMIN endpoint, got %d", rec.Code)
	}

	var errResp response.Response
	_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
	if errResp.Success {
		t.Errorf("expected success to be false, got true")
	}

	// Skenario 2: User dengan role ADMIN mengakses endpoint ADMIN -> 200 OK
	adminToken, _ := jwtManager.Generate(uuid.New(), domain.RoleAdmin)
	req = httptest.NewRequest(http.MethodGet, "/admin/dashboard", nil)
	req.Header.Set("Authorization", "Bearer "+adminToken)
	rec = httptest.NewRecorder()
	protectedHandler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 OK for ADMIN role on ADMIN endpoint, got %d", rec.Code)
	}
}
