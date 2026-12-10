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

func TestLoginIntegration(t *testing.T) {

	dsn := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")

	if dsn == "" {
		t.Skip("integration database not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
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

	manager := testTokenManager(t)

	gin.SetMode(gin.TestMode)

	router := gin.New()

	RegisterRoutes(router, pool)

	if err := RegisterLoginRoutes(router, pool, manager); err != nil {
		t.Fatal(err)
	}

	email := fmt.Sprintf(
		"login-test-%d@example.com",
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

	body, _ := json.Marshal(RegisterRequest{
		DisplayName: "Login Test",
		Email:       email,
		Password:    password,
	})

	registration := registrationRequest(router, string(body))

	if registration.Code != http.StatusCreated {
		t.Fatalf("registration failed: %d", registration.Code)
	}

	var registered struct {
		User User `json:"user"`
	}

	if err := json.Unmarshal(
		registration.Body.Bytes(),
		&registered,
	); err != nil || registered.User.ID == "" {
		t.Fatal("invalid registration response")
	}

	login := func(address, suppliedPassword string) *httptest.ResponseRecorder {

		body, _ := json.Marshal(LoginRequest{
			Email:    address,
			Password: suppliedPassword,
		})

		req := httptest.NewRequest(
			http.MethodPost,
			"/api/v1/auth/login",
			strings.NewReader(string(body)),
		)

		req.Header.Set("Content-Type", "application/json")

		response := httptest.NewRecorder()

		router.ServeHTTP(response, req)

		return response
	}

	t.Run("SuccessfulLogin", func(t *testing.T) {

		response := login(strings.ToUpper(email), password)

		if response.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", response.Code)
		}

		var result struct {
			AccessToken string `json:"access_token"`
			TokenType   string `json:"token_type"`
			ExpiresIn   int    `json:"expires_in"`
			User        User   `json:"user"`
		}

		if err := json.Unmarshal(
			response.Body.Bytes(),
			&result,
		); err != nil {
			t.Fatal("invalid login response")
		}

		userID, err := manager.Verify(result.AccessToken)

		if err != nil ||
			userID != registered.User.ID ||
			result.User.ID != userID {

			t.Fatal("access token identity mismatch")
		}

		if result.TokenType != "Bearer" ||
			result.ExpiresIn != 900 {

			t.Fatal("incorrect token configuration")
		}

		if strings.Contains(response.Body.String(), password) ||
			strings.Contains(response.Body.String(), "password_hash") {

			t.Fatal("password information exposed")
		}
	})

	t.Run("WrongPassword", func(t *testing.T) {

		response := login(email, "Incorrect-Password-123")

		if response.Code != http.StatusUnauthorized {
			t.Fatal("incorrect password accepted")
		}
	})

	t.Run("UnknownUser", func(t *testing.T) {

		response := login("missing-"+email, password)

		if response.Code != http.StatusUnauthorized {
			t.Fatal("unknown user accepted")
		}
	})

	t.Run("InactiveAccount", func(t *testing.T) {

		_, err := pool.Exec(ctx, `
			UPDATE users
			SET is_active = FALSE
			WHERE email = $1
		`, email)

		if err != nil {
			t.Fatal("test account update failed")
		}

		response := login(email, password)

		if response.Code != http.StatusUnauthorized {
			t.Fatal("inactive account accepted")
		}
	})
}
