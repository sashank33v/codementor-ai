package main

import (
	"strings"
	"testing"
)

func TestRunMissingDatabaseURL(t *testing.T) {

	t.Setenv("PORT", "8080")
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "")

	err := run()

	if err == nil {
		t.Fatal("expected missing database URL error")
	}

	if err.Error() != "DATABASE_URL is required" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRunInvalidDatabaseURL(t *testing.T) {

	t.Setenv("PORT", "8080")
	t.Setenv("APP_ENV", "test")
	t.Setenv("DATABASE_URL", "postgres://%")

	err := run()

	if err == nil {
		t.Fatal("expected invalid database configuration error")
	}

	if !strings.Contains(
		err.Error(),
		"database startup failed",
	) {
		t.Fatalf("unexpected error: %v", err)
	}
}
