package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	"github.com/sashank33v/codementor-ai/backend/internal/config"
	"github.com/sashank33v/codementor-ai/backend/internal/database"
	"github.com/sashank33v/codementor-ai/backend/internal/routes"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("Application startup failed: %v", err)
	}
}

func run() error {

	// 1. Load application configuration.
	cfg, err := config.Load()

	if err != nil {
		return fmt.Errorf("configuration error: %w", err)
	}

	// 2. Validate mandatory database configuration.
	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		return errors.New("DATABASE_URL is required")
	}

	// 3. Initialize database connection pool.
	ctx := context.Background()

	pool, err := database.Connect(
		ctx,
		cfg.DatabaseURL,
	)

	if err != nil {
		// Avoid exposing database credentials in logs.
		return errors.New(
			"database startup failed: check DATABASE_URL and PostgreSQL availability",
		)
	}

	// 4. Release database resources when run() returns.
	defer pool.Close()

	log.Println("PostgreSQL connection pool initialized successfully")

	// Initialize reusable Python AI service client.
	aiClient, err := ai.New(cfg.AIServiceURL)

	if err != nil {
		return fmt.Errorf(
			"AI client initialization failed: %w",
			err,
		)
	}

	defer aiClient.Close()

	log.Println("Python AI service HTTP client initialized successfully")
	// 5. Configure Gin environment.
	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	// 6. Initialize HTTP router.
	router := gin.New()

	// Disable trusting proxy-provided client IP headers.
	if err := router.SetTrustedProxies(nil); err != nil {
		return fmt.Errorf("trusted proxy configuration failed: %w", err)
	}

	router.Use(gin.Logger())
	router.Use(gin.Recovery())

	// 7. Register application routes.
	routes.Register(router, pool.Ping, aiClient.Ping)

	// 8. Start HTTP server.
	log.Printf(
		"CodeMentor AI backend starting on port %s [%s]",
		cfg.Port,
		cfg.Environment,
	)

	if err := router.Run(":" + cfg.Port); err != nil {
		return fmt.Errorf("HTTP server failed: %w", err)
	}

	return nil
}
