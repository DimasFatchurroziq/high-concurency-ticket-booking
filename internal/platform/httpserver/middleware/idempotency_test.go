package middleware_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
)

func TestIdempotencyGuard_MissingHeader(t *testing.T) {
	// Dummy client without connection since missing header check happens before Redis
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer client.Close()

	mgr := middleware.NewIdempotencyManager(client, 15*time.Minute)
	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Success(w, http.StatusOK, "OK", nil)
	})

	handler := mgr.Guard()(dummyHandler)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/bookings", nil)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	// Must reject with 400 Bad Request
	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request for missing X-Idempotency-Key, got %d", rec.Code)
	}
}

func TestIdempotencyGuard_DuplicateKeyRejection(t *testing.T) {
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		t.Skip("Redis is not available locally, skipping integration check")
	}

	mgr := middleware.NewIdempotencyManager(client, 15*time.Minute)
	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Success(w, http.StatusOK, "OK", nil)
	})

	handler := mgr.Guard()(dummyHandler)

	testKey := "test-idem-key-" + time.Now().Format("20060102150405.000000")
	defer func() {
		_ = mgr.ReleaseKey(context.Background(), testKey)
	}()

	// Request 1: First attempt -> 200 OK
	req1 := httptest.NewRequest(http.MethodPost, "/api/v1/bookings", nil)
	req1.Header.Set("X-Idempotency-Key", testKey)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	if rec1.Code != http.StatusOK {
		t.Errorf("expected 200 OK for first request, got %d", rec1.Code)
	}

	// Request 2: Duplicate key -> 409 Conflict
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/bookings", nil)
	req2.Header.Set("X-Idempotency-Key", testKey)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusConflict {
		t.Errorf("expected 409 Conflict for duplicate idempotency key, got %d", rec2.Code)
	}
}
