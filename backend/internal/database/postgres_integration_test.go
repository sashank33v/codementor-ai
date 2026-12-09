package database

import (
	"context"
	"math"
	"os"
	"testing"
	"time"
)

func TestIntegrationPostgres(t *testing.T) {
	databaseURL := os.Getenv(
		"CODEMENTOR_TEST_DATABASE_URL",
	)

	if databaseURL == "" {
		t.Skip("test database URL not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)
	defer cancel()

	pool, err := Connect(ctx, databaseURL)

	if err != nil {
		t.Fatalf("database connection failed: %v", err)
	}

	defer pool.Close()

	t.Run("DatabaseQuery", func(t *testing.T) {
		var result int

		err := pool.QueryRow(
			ctx,
			"SELECT 1",
		).Scan(&result)

		if err != nil {
			t.Fatalf("query failed: %v", err)
		}

		if result != 1 {
			t.Fatalf("expected 1, got %d", result)
		}
	})

	t.Run("DatabaseIdentity", func(t *testing.T) {
		var databaseName string

		err := pool.QueryRow(
			ctx,
			"SELECT current_database()",
		).Scan(&databaseName)

		if err != nil {
			t.Fatalf("query failed: %v", err)
		}

		if databaseName != "codementor_ai" {
			t.Fatalf("unexpected database: %s", databaseName)
		}
	})

	t.Run("PgvectorExtension", func(t *testing.T) {
		var installed bool

		err := pool.QueryRow(
			ctx,
			`SELECT EXISTS (
				SELECT 1 FROM pg_extension
				WHERE extname = 'vector'
			)`,
		).Scan(&installed)

		if err != nil {
			t.Fatalf("query failed: %v", err)
		}

		if !installed {
			t.Fatal("pgvector extension missing")
		}
	})

	t.Run("VectorDistance", func(t *testing.T) {
		var distance float64

		err := pool.QueryRow(
			ctx,
			`SELECT '[1,2,3]'::vector
				<-> '[4,5,6]'::vector`,
		).Scan(&distance)

		if err != nil {
			t.Fatalf("vector query failed: %v", err)
		}

		expected := math.Sqrt(27)

		if math.Abs(distance-expected) > 1e-6 {
			t.Fatalf(
				"expected %f, got %f",
				expected,
				distance,
			)
		}
	})

	t.Run("CosineSimilarity", func(t *testing.T) {
		var similarity float64

		err := pool.QueryRow(
			ctx,
			`SELECT 1 - (
				'[1,2,3]'::vector
				<=> '[1,2,3]'::vector
			)`,
		).Scan(&similarity)

		if err != nil {
			t.Fatalf("similarity query failed: %v", err)
		}

		if math.Abs(similarity-1) > 1e-6 {
			t.Fatalf(
				"expected similarity 1, got %f",
				similarity,
			)
		}
	})
}
