package handlers

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const dependencyTimeout = 2 * time.Second

func checkDependency(
	parent context.Context,
	ping func(context.Context) error,
) (string, int64) {

	start := time.Now()

	ctx, cancel := context.WithTimeout(
		parent,
		dependencyTimeout,
	)

	defer cancel()

	status := "up"

	if ping == nil ||
		ping(ctx) != nil ||
		ctx.Err() != nil {

		status = "down"
	}

	return status, time.Since(start).Milliseconds()
}

func Readiness(
	databasePing func(context.Context) error,
	aiPing func(context.Context) error,
) gin.HandlerFunc {

	return func(c *gin.Context) {

		dbStatus, dbLatency := checkDependency(
			c.Request.Context(),
			databasePing,
		)

		aiStatus, aiLatency := checkDependency(
			c.Request.Context(),
			aiPing,
		)

		status := "ready"
		statusCode := http.StatusOK

		if dbStatus != "up" || aiStatus != "up" {

			status = "not_ready"
			statusCode = http.StatusServiceUnavailable
		}

		c.Header("Cache-Control", "no-store")

		c.JSON(statusCode, gin.H{
			"status":  status,
			"service": "codementor-backend",

			"dependencies": gin.H{
				"postgresql": gin.H{
					"status":     dbStatus,
					"latency_ms": dbLatency,
				},

				"ai_service": gin.H{
					"status":     aiStatus,
					"latency_ms": aiLatency,
				},
			},

			"timestamp": time.Now().UTC().Format(
				time.RFC3339,
			),
		})
	}
}
