package response

import (
	"encoding/json"
	"net/http"
)

// Response defines the standardized JSON envelope.
type Response struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Data    any    `json:"data,omitempty"`
	Errors  any    `json:"errors,omitempty"`
}

// JSON sends a JSON response with status code.
func JSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

// Success sends a successful JSON response envelope.
func Success(w http.ResponseWriter, statusCode int, message string, data any) {
	JSON(w, statusCode, Response{
		Success: true,
		Message: message,
		Data:    data,
	})
}

// Error sends an error JSON response envelope.
func Error(w http.ResponseWriter, statusCode int, message string, errors any) {
	JSON(w, statusCode, Response{
		Success: false,
		Message: message,
		Errors:  errors,
	})
}
