package response_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ticket-booking-go/internal/platform/httpserver/response"
)

func TestResponse_Success(t *testing.T) {
	w := httptest.NewRecorder()
	response.Success(w, http.StatusOK, "success message", map[string]string{"foo": "bar"})

	if w.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", w.Code)
	}

	var res response.Response
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if !res.Success {
		t.Errorf("expected Success true, got false")
	}
	if res.Message != "success message" {
		t.Errorf("expected message 'success message', got '%s'", res.Message)
	}
}

func TestResponse_Error(t *testing.T) {
	w := httptest.NewRecorder()
	response.Error(w, http.StatusBadRequest, "invalid request", "email is required")

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", w.Code)
	}

	var res response.Response
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}

	if res.Success {
		t.Errorf("expected Success false, got true")
	}
	if res.Message != "invalid request" {
		t.Errorf("expected message 'invalid request', got '%s'", res.Message)
	}
}
