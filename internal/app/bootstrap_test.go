package app_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap/zaptest"

	"ticket-booking-go/internal/app"
	"ticket-booking-go/internal/platform/config"
)

func TestNewRouter_HealthEndpoint(t *testing.T) {
	cfg := &config.Config{
		App: config.AppConfig{Env: "test", Port: "8080"},
		Security: config.SecurityConfig{
			JWTSecret: "test-jwt-secret-min-32-chars-long-security",
			JWTExpiry: time.Hour,
		},
		Payment: config.PaymentConfig{
			GatewaySecret: "test-payment-secret-32-chars-minimum",
		},
	}

	router := app.NewRouter(app.Dependencies{
		Config: cfg,
		Logger: zaptest.NewLogger(t),
	})

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on /health, got %d", rec.Code)
	}
}
