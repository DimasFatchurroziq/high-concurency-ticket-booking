package middleware_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.uber.org/zap/zaptest"

	"ticket-booking-go/internal/platform/httpserver/middleware"
	"ticket-booking-go/internal/platform/httpserver/response"
)

func TestZapLoggerAndRecoverer(t *testing.T) {
	log := zaptest.NewLogger(t)

	// 1. Normal request passes through ZapLogger
	okHandler := middleware.ZapRecoverer(log)(middleware.ZapLogger(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response.Success(w, http.StatusOK, "ok", nil)
	})))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	okHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}

	// 2. Panic inside handler is recovered and returns 500 JSON envelope
	panicHandler := middleware.ZapRecoverer(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("unexpected nil pointer")
	}))

	reqPanic := httptest.NewRequest(http.MethodGet, "/panic", nil)
	recPanic := httptest.NewRecorder()
	panicHandler.ServeHTTP(recPanic, reqPanic)
	if recPanic.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 Internal Server Error after panic, got %d", recPanic.Code)
	}

	var errResp response.Response
	if err := json.Unmarshal(recPanic.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("expected valid JSON error envelope, got %v", err)
	}
	if errResp.Success {
		t.Error("expected success=false on recovered panic")
	}
}
