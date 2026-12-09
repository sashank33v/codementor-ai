package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestHealthEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	Register(router, nil, nil)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/health",
		nil,
	)

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf(
			"expected status 200, got %d",
			recorder.Code,
		)
	}

	var response map[string]string

	err := json.Unmarshal(recorder.Body.Bytes(), &response)

	if err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}

	if response["status"] != "healthy" {
		t.Errorf("unexpected health status: %s", response["status"])
	}

	if response["service"] != "codementor-backend" {
		t.Errorf("unexpected service: %s", response["service"])
	}

	if response["version"] != "0.1.0" {
		t.Errorf("unexpected version: %s", response["version"])
	}

	if _, err := time.Parse(
		time.RFC3339,
		response["timestamp"],
	); err != nil {
		t.Errorf("invalid timestamp: %v", err)
	}
}

func TestUnknownEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	Register(router, nil, nil)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/unknown",
		nil,
	)

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Errorf("expected status 404, got %d", recorder.Code)
	}
}
