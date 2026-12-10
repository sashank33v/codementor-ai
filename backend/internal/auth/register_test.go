package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func registrationRequest(
	router *gin.Engine,
	body string,
) *httptest.ResponseRecorder {

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/register",
		strings.NewReader(body),
	)

	req.Header.Set("Content-Type", "application/json")

	recorder := httptest.NewRecorder()

	router.ServeHTTP(recorder, req)

	return recorder
}

func TestInvalidRegistration(t *testing.T) {

	gin.SetMode(gin.TestMode)

	router := gin.New()

	RegisterRoutes(router, nil)

	tests := []string{
		`{}`,
		`invalid-json`,
		`{"unexpected":"field"}`,
		`{"display_name":"Test","email":"invalid","password":"Example-Strong-Password"}`,
		`{"display_name":"Test","email":"test@example.com","password":"short"}`,
	}

	for _, body := range tests {

		response := registrationRequest(router, body)

		if response.Code != http.StatusBadRequest {
			t.Fatalf(
				"expected 400, got %d",
				response.Code,
			)
		}
	}
}

func TestRegistrationIntegration(t *testing.T) {

	dsn := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")

	if dsn == "" {
		t.Skip("integration database not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		15*time.Second,
	)

	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)

	if err != nil {
		t.Fatal("database connection failed")
	}

	defer pool.Close()

	var databaseName string

	err = pool.QueryRow(
		ctx,
		"SELECT current_database()",
	).Scan(&databaseName)

	if err != nil || databaseName != "codementor_ai" {
		t.Fatal("unexpected integration database")
	}

	email := fmt.Sprintf(
		"registration-test-%d@example.com",
		time.Now().UnixNano(),
	)

	password := "Example-Strong-Password-123"

	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)
		defer cleanupCancel()

		_, err := pool.Exec(
			cleanupCtx,
			"DELETE FROM users WHERE email = $1",
			email,
		)

		if err != nil {
			t.Error("test user cleanup failed")
		}
	}()

	gin.SetMode(gin.TestMode)

	router := gin.New()

	RegisterRoutes(router, pool)

	makeBody := func(address string) string {

		body, _ := json.Marshal(RegisterRequest{
			DisplayName: "Registration Test",
			Email:       address,
			Password:    password,
		})

		return string(body)
	}

	// Successful registration.
	response := registrationRequest(
		router,
		makeBody(email),
	)

	if response.Code != http.StatusCreated {
		t.Fatalf(
			"expected 201, got %d: %s",
			response.Code,
			response.Body.String(),
		)
	}

	var result struct {
		User User `json:"user"`
	}

	if err := json.Unmarshal(
		response.Body.Bytes(),
		&result,
	); err != nil || result.User.ID == "" {

		t.Fatal("invalid registration response")
	}

	if strings.Contains(response.Body.String(), password) ||
		strings.Contains(response.Body.String(), "password_hash") {

		t.Fatal("password information exposed")
	}

	// Verify stored hash and default preferences.
	var storedHash, difficulty, practiceMode string

	err = pool.QueryRow(ctx, `
		SELECT u.password_hash,
		       p.preferred_difficulty,
		       p.preferred_practice_mode
		FROM users u
		JOIN user_preferences p ON p.user_id = u.id
		WHERE u.email = $1
	`, email).Scan(
		&storedHash,
		&difficulty,
		&practiceMode,
	)

	if err != nil {
		t.Fatal("user or preferences not found")
	}

	if storedHash == password ||
		!VerifyPassword(password, storedHash) {

		t.Fatal("password storage verification failed")
	}

	if difficulty != "easy" || practiceMode != "guided" {
		t.Fatal("incorrect default preferences")
	}

	// Case-insensitive duplicate email protection.
	duplicate := registrationRequest(
		router,
		makeBody(strings.ToUpper(email)),
	)

	if duplicate.Code != http.StatusConflict {
		t.Fatalf(
			"expected 409, got %d",
			duplicate.Code,
		)
	}
}
