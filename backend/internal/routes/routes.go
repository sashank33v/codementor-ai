package routes

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/sashank33v/codementor-ai/backend/internal/handlers"
)

func Register(
	router *gin.Engine,
	databasePing func(context.Context) error,
	aiPing func(context.Context) error,
) {

	api := router.Group("/api/v1")

	api.GET("/health", handlers.Health)

	api.GET(
		"/ready",
		handlers.Readiness(databasePing, aiPing),
	)
}
