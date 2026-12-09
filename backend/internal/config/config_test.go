package config

import "testing"

func TestLoadDefaults(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("APP_ENV", "")

	cfg, err := Load()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != "8080" {
		t.Errorf("expected port 8080, got %s", cfg.Port)
	}

	if cfg.Environment != "development" {
		t.Errorf("expected development, got %s", cfg.Environment)
	}
}

func TestLoadCustomConfiguration(t *testing.T) {
	t.Setenv("PORT", "9090")
	t.Setenv("APP_ENV", "production")

	cfg, err := Load()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.Port != "9090" {
		t.Errorf("expected port 9090, got %s", cfg.Port)
	}

	if cfg.Environment != "production" {
		t.Errorf("expected production, got %s", cfg.Environment)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	t.Setenv("APP_ENV", "test")

	for _, port := range []string{"abc", "0", "-1", "65536"} {
		t.Setenv("PORT", port)

		if _, err := Load(); err == nil {
			t.Errorf("expected error for port %q", port)
		}
	}
}

func TestLoadInvalidEnvironment(t *testing.T) {
	t.Setenv("PORT", "8080")
	t.Setenv("APP_ENV", "invalid")

	if _, err := Load(); err == nil {
		t.Error("expected invalid environment error")
	}
}
func TestLoadDatabaseURL(t *testing.T) {
	t.Setenv("PORT", "8080")
	t.Setenv("APP_ENV", "test")

	expectedURL := "postgres://test:test@localhost:5434/testdb"

	t.Setenv("DATABASE_URL", expectedURL)

	cfg, err := Load()

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.DatabaseURL != expectedURL {
		t.Error("DATABASE_URL was not loaded correctly")
	}
}
