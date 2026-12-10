package handlers

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	databaseTimeout = 2 * time.Second
	aiTimeout       = 3 * time.Second
)

func checkDependency(
	parent context.Context,
	ping func(context.Context) error,
	timeout time.Duration,
) (string, int64) {

	start := time.Now()

	ctx, cancel := context.WithTimeout(parent, timeout)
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

		ctx := c.Request.Context()

		var wg sync.WaitGroup

		var dbStatus, aiStatus string
		var dbLatency, aiLatency int64

		wg.Add(2)

		go func() {
			defer wg.Done()

			dbStatus, dbLatency = checkDependency(
				ctx,
				databasePing,
				databaseTimeout,
			)
		}()

		go func() {
			defer wg.Done()

			aiStatus, aiLatency = checkDependency(
				ctx,
				aiPing,
				aiTimeout,
			)
		}()

		wg.Wait()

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
