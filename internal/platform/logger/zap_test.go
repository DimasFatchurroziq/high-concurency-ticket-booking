package logger_test

import (
	"testing"

	"ticket-booking-go/internal/platform/logger"
)

func TestNewLogger(t *testing.T) {
	devLogger, err := logger.NewLogger("development")
	if err != nil {
		t.Fatalf("failed to create dev logger: %v", err)
	}
	if devLogger == nil {
		t.Fatal("expected dev logger to not be nil")
	}

	prodLogger, err := logger.NewLogger("production")
	if err != nil {
		t.Fatalf("failed to create prod logger: %v", err)
	}
	if prodLogger == nil {
		t.Fatal("expected prod logger to not be nil")
	}
}
