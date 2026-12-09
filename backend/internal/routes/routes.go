package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/sashank33v/codementor-ai/backend/internal/handlers"
)

func Register(router *gin.Engine) {
	api := router.Group("/api/v1")

	api.GET("/health", handlers.Health)
}
