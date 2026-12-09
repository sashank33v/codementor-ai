package main

import (
	"log"

	"github.com/gin-gonic/gin"
	"github.com/sashank33v/codementor-ai/backend/internal/config"
	"github.com/sashank33v/codementor-ai/backend/internal/routes"
)

func main() {
	cfg, err := config.Load()

	if err != nil {
		log.Fatalf("Configuration error: %v", err)
	}

	if cfg.Environment == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	router := gin.New()

	router.Use(gin.Logger())
	router.Use(gin.Recovery())

	routes.Register(router)

	log.Printf(
		"CodeMentor AI backend starting on port %s [%s]",
		cfg.Port,
		cfg.Environment,
	)

	if err := router.Run(":" + cfg.Port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}
