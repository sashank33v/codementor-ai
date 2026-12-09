package routes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// Common helper to execute readiness requests.
func requestReadiness(
	ping func(context.Context) error,
) *httptest.ResponseRecorder {

	gin.SetMode(gin.TestMode)

	router := gin.New()

	Register(router, ping, func(ctx context.Context) error {
		return nil
	})

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/ready",
		nil,
	)

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	return recorder
}

// TEST 1: Database available.
func TestReadinessDatabaseAvailable(t *testing.T) {

	ping := func(ctx context.Context) error {
		return nil
	}

	recorder := requestReadiness(ping)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}

	var response struct {
		Status       string `json:"status"`
		Dependencies map[string]struct {
			Status    string `json:"status"`
			LatencyMS int64  `json:"latency_ms"`
		} `json:"dependencies"`
	}

	if err := json.Unmarshal(
		recorder.Body.Bytes(),
		&response,
	); err != nil {
		t.Fatal(err)
	}

	if response.Status != "ready" {
		t.Fatal("expected ready status")
	}

	db, exists := response.Dependencies["postgresql"]

	if !exists || db.Status != "up" {
		t.Fatal("expected PostgreSQL status up")
	}

	if db.LatencyMS < 0 {
		t.Fatal("invalid latency")
	}

	if recorder.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("readiness response must not be cached")
	}
}

// TEST 2: Database unavailable.
func TestReadinessDatabaseUnavailable(t *testing.T) {

	ping := func(ctx context.Context) error {
		return errors.New("database connection refused")
	}

	recorder := requestReadiness(ping)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", recorder.Code)
	}

	if !strings.Contains(
		recorder.Body.String(),
		`"status":"not_ready"`,
	) {
		t.Fatal("expected not_ready status")
	}
}

// TEST 3: Database timeout.
func TestReadinessDatabaseTimeout(t *testing.T) {

	ping := func(ctx context.Context) error {

		<-ctx.Done()

		return ctx.Err()
	}

	start := time.Now()

	recorder := requestReadiness(ping)

	elapsed := time.Since(start)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", recorder.Code)
	}

	if elapsed < 1900*time.Millisecond ||
		elapsed > 3*time.Second {

		t.Fatalf("unexpected timeout duration: %v", elapsed)
	}
}

// TEST 4: Missing dependency.
func TestReadinessMissingDependency(t *testing.T) {

	recorder := requestReadiness(nil)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", recorder.Code)
	}
}

// TEST 5: Sensitive error protection.
func TestReadinessDoesNotExposeInternalErrors(t *testing.T) {

	ping := func(ctx context.Context) error {
		return errors.New("private-test-database-error")
	}

	recorder := requestReadiness(ping)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", recorder.Code)
	}

	if strings.Contains(
		recorder.Body.String(),
		"private-test-database-error",
	) {
		t.Fatal("internal error exposed")
	}
}

// TEST 6: Health remains independent of database.
func TestHealthWithUnavailableDatabase(t *testing.T) {

	gin.SetMode(gin.TestMode)

	router := gin.New()

	Register(router, func(ctx context.Context) error {
		t.Error("health endpoint must not ping database")
		return errors.New("database unavailable")
	}, nil)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/health",
		nil,
	)

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
}
func TestReadinessWithUnavailableAI(t *testing.T) {

	gin.SetMode(gin.TestMode)

	router := gin.New()

	Register(
		router,
		func(ctx context.Context) error {
			return nil
		},
		func(ctx context.Context) error {
			return errors.New("AI service unavailable")
		},
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/ready",
		nil,
	)

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", recorder.Code)
	}

	var response struct {
		Status       string `json:"status"`
		Dependencies map[string]struct {
			Status string `json:"status"`
		} `json:"dependencies"`
	}

	if err := json.Unmarshal(
		recorder.Body.Bytes(),
		&response,
	); err != nil {
		t.Fatal(err)
	}

	if response.Status != "not_ready" {
		t.Fatal("expected not_ready")
	}

	if response.Dependencies["postgresql"].Status != "up" {
		t.Fatal("expected PostgreSQL up")
	}

	if response.Dependencies["ai_service"].Status != "down" {
		t.Fatal("expected AI service down")
	}
}
