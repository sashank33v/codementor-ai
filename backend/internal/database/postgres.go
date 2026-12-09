package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func Connect(
	ctx context.Context,
	databaseURL string,
) (*pgxpool.Pool, error) {

	// Validate database URL.
	if strings.TrimSpace(databaseURL) == "" {
		return nil, errors.New("DATABASE_URL is required")
	}

	// Parse PostgreSQL configuration.
	cfg, err := pgxpool.ParseConfig(databaseURL)

	if err != nil {
		return nil, errors.New(
			"invalid PostgreSQL connection configuration",
		)
	}

	// Configure connection pool.
	cfg.MaxConns = 10
	cfg.MinConns = 1

	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 15 * time.Minute
	cfg.HealthCheckPeriod = time.Minute

	cfg.ConnConfig.ConnectTimeout = 5 * time.Second

	// Limit initial connectivity verification time.
	connectCtx, cancel := context.WithTimeout(
		ctx,
		10*time.Second,
	)

	defer cancel()

	// Initialize connection pool.
	pool, err := pgxpool.NewWithConfig(
		connectCtx,
		cfg,
	)

	if err != nil {
		return nil, fmt.Errorf(
			"failed to initialize database pool: %w",
			err,
		)
	}

	// Verify actual database connectivity.
	if err := pool.Ping(connectCtx); err != nil {
		pool.Close()

		return nil, fmt.Errorf(
			"database connection failed: %w",
			err,
		)
	}

	return pool, nil
}
