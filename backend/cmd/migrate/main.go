package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("Migration failed: %v", err)
	}
}

func run() error {
	// Validate the command.
	if len(os.Args) != 2 {
		return fmt.Errorf("usage: migrate [up|status]")
	}

	command := os.Args[1]

	if command != "up" && command != "status" {
		return fmt.Errorf("unsupported command: %s", command)
	}

	// Load database credentials from environment.
	databaseURL := os.Getenv("DATABASE_URL")

	if strings.TrimSpace(databaseURL) == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	// Configure migration timeout.
	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Minute,
	)

	defer cancel()

	// Initialize PostgreSQL connection.
	db, err := sql.Open("pgx", databaseURL)

	if err != nil {
		return fmt.Errorf("failed to initialize database connection")
	}

	defer db.Close()

	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)

	// Verify database connectivity.
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("database connection failed: %w", err)
	}

	// Configure PostgreSQL dialect.
	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("failed to configure dialect: %w", err)
	}

	// Execute the requested migration operation.
	switch command {
	case "up":
		return goose.UpContext(ctx, db, "migrations")

	case "status":
		return goose.StatusContext(ctx, db, "migrations")
	}

	return nil
}
