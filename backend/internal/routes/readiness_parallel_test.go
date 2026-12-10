package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestReadinessParallelChecks(t *testing.T) {

	gin.SetMode(gin.TestMode)

	databaseStarted := make(chan struct{})
	aiStarted := make(chan struct{})

	databasePing := func(ctx context.Context) error {

		close(databaseStarted)

		select {
		case <-aiStarted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	aiPing := func(ctx context.Context) error {

		close(aiStarted)

		select {
		case <-databaseStarted:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	router := gin.New()

	Register(router, databasePing, aiPing)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/ready",
		nil,
	)

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf(
			"parallel dependency checks failed: %d",
			recorder.Code,
		)
	}
}
