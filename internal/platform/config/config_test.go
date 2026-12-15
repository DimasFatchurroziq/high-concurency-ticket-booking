package config_test

import (
	"os"
	"testing"
	"time"

	"ticket-booking-go/internal/platform/config"
)

func TestLoadConfig_Defaults(t *testing.T) {
	cfg, err := config.LoadConfig("")
	if err != nil {
		t.Fatalf("unexpected error loading config: %v", err)
	}

	if cfg.App.Env != "development" {
		t.Errorf("expected App.Env to be 'development', got %s", cfg.App.Env)
	}

	if cfg.App.Port != "8080" {
		t.Errorf("expected App.Port to be '8080', got %s", cfg.App.Port)
	}

	if cfg.Database.Port != "5434" {
		t.Errorf("expected Database.Port to be '5434', got %s", cfg.Database.Port)
	}

	if cfg.Redis.Port != "6379" {
		t.Errorf("expected Redis.Port to be '6379', got %s", cfg.Redis.Port)
	}

	if cfg.Security.JWTExpiry != 24*time.Hour {
		t.Errorf("expected JWTExpiry to be 24h, got %v", cfg.Security.JWTExpiry)
	}
}

func TestLoadConfig_CustomEnv(t *testing.T) {
	os.Setenv("APP_PORT", "9090")
	os.Setenv("APP_ENV", "production")
	defer func() {
		os.Unsetenv("APP_PORT")
		os.Unsetenv("APP_ENV")
	}()

	cfg, err := config.LoadConfig("")
	if err != nil {
		t.Fatalf("unexpected error loading config: %v", err)
	}

	if cfg.App.Port != "9090" {
		t.Errorf("expected App.Port to be '9090', got %s", cfg.App.Port)
	}
	if cfg.App.Env != "production" {
		t.Errorf("expected App.Env to be 'production', got %s", cfg.App.Env)
	}
}
