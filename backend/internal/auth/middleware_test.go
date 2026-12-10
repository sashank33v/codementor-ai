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
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func profileRequest(
	router *gin.Engine,
	headers ...string,
) *httptest.ResponseRecorder {

	req := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/auth/me",
		nil,
	)

	for _, header := range headers {
		req.Header.Add("Authorization", header)
	}

	response := httptest.NewRecorder()

	router.ServeHTTP(response, req)

	return response
}

func TestMiddlewareRejectsUnauthorizedRequests(t *testing.T) {

	gin.SetMode(gin.TestMode)

	manager := testTokenManager(t)

	router := gin.New()

	// Invalid tokens must be rejected before accessing DB.
	RegisterProtectedRoutes(router, nil, manager)

	valid, err := manager.Issue(testUserID, testSessionID)

	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()

	expired, err := jwt.NewWithClaims(
		jwt.SigningMethodHS256,
		AccessClaims{
			TokenUse:  "access",
			SessionID: testSessionID,
			RegisteredClaims: jwt.RegisteredClaims{
				Subject:   testUserID,
				Issuer:    tokenIssuer,
				Audience:  jwt.ClaimStrings{tokenAudience},
				IssuedAt:  jwt.NewNumericDate(now.Add(-time.Hour)),
				ExpiresAt: jwt.NewNumericDate(now.Add(-time.Minute)),
			},
		},
	).SignedString(manager.key)

	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name    string
		headers []string
	}{
		{"MissingToken", nil},
		{"EmptyToken", []string{"Bearer"}},
		{"WrongScheme", []string{"Basic " + valid}},
		{"MalformedToken", []string{"Bearer invalid"}},
		{"TamperedToken", []string{"Bearer " + valid + "x"}},
		{"ExpiredToken", []string{"Bearer " + expired}},
		{"ExtraFields", []string{"Bearer " + valid + " extra"}},
		{"DuplicateHeaders", []string{
			"Bearer " + valid,
			"Bearer " + valid,
		}},
		{"OversizedToken", []string{
			"Bearer " + strings.Repeat("a", 5000),
		}},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			response := profileRequest(
				router,
				tt.headers...,
			)

			if response.Code != http.StatusUnauthorized {
				t.Fatalf(
					"expected 401, got %d",
					response.Code,
				)
			}

			if response.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("missing authentication challenge")
			}

			if response.Header().Get("Cache-Control") != "no-store" {
				t.Fatal("missing cache protection")
			}
		})
	}
}

func TestProtectedProfileIntegration(t *testing.T) {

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

	RegisterProtectedRoutes(router, pool, manager)

	email := fmt.Sprintf(
		"profile-test-%d@example.com",
		time.Now().UnixNano(),
	)

	password := "Example-Strong-Password-123"

	defer func() {

		cleanupCtx, cleanupCancel := context.WithTimeout(
			context.Background(),
			5*time.Second,
		)

		defer cleanupCancel()

		if _, err := pool.Exec(
			cleanupCtx,
			"DELETE FROM users WHERE email = $1",
			email,
		); err != nil {
			t.Error("test account cleanup failed")
		}
	}()

	// Register test account.
	body, _ := json.Marshal(RegisterRequest{
		DisplayName: "Profile Test",
		Email:       email,
		Password:    password,
	})

	registered := registrationRequest(
		router,
		string(body),
	)

	if registered.Code != http.StatusCreated {
		t.Fatal("registration failed")
	}

	// Obtain real JWT through login.
	loginBody, _ := json.Marshal(LoginRequest{
		Email:    email,
		Password: password,
	})

	req := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/login",
		strings.NewReader(string(loginBody)),
	)

	req.Header.Set("Content-Type", "application/json")

	loginResponse := httptest.NewRecorder()

	router.ServeHTTP(loginResponse, req)

	if loginResponse.Code != http.StatusOK {
		t.Fatal("login failed")
	}

	var login struct {
		AccessToken string `json:"access_token"`
		User        User   `json:"user"`
	}

	if err := json.Unmarshal(
		loginResponse.Body.Bytes(),
		&login,
	); err != nil || login.AccessToken == "" {
		t.Fatal("invalid login response")
	}

	header := "Bearer " + login.AccessToken

	t.Run("ValidToken", func(t *testing.T) {

		response := profileRequest(router, header)

		if response.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", response.Code)
		}

		var result struct {
			User User `json:"user"`
		}

		if err := json.Unmarshal(
			response.Body.Bytes(),
			&result,
		); err != nil {
			t.Fatal("invalid profile response")
		}

		if result.User.ID != login.User.ID ||
			result.User.Email != email {

			t.Fatal("authenticated user identity mismatch")
		}

		if strings.Contains(response.Body.String(), "password_hash") ||
			strings.Contains(response.Body.String(), password) {

			t.Fatal("password information exposed")
		}
	})

	t.Run("InactiveAccount", func(t *testing.T) {

		_, err := pool.Exec(ctx, `
			UPDATE users
			SET is_active = FALSE
			WHERE email = $1
		`, email)

		if err != nil {
			t.Fatal("account deactivation failed")
		}

		response := profileRequest(router, header)

		if response.Code != http.StatusUnauthorized {
			t.Fatal("inactive account accessed protected API")
		}
	})

	t.Run("ReactivatedAccount", func(t *testing.T) {

		_, err := pool.Exec(ctx, `
			UPDATE users
			SET is_active = TRUE
			WHERE email = $1
		`, email)

		if err != nil {
			t.Fatal("account reactivation failed")
		}

		response := profileRequest(router, header)

		if response.Code != http.StatusOK {
			t.Fatal("active account rejected")
		}
	})

	t.Run("DeletedAccount", func(t *testing.T) {

		_, err := pool.Exec(
			ctx,
			"DELETE FROM users WHERE email = $1",
			email,
		)

		if err != nil {
			t.Fatal("test account deletion failed")
		}

		response := profileRequest(router, header)

		if response.Code != http.StatusUnauthorized {
			t.Fatal("deleted account accessed protected API")
		}
	})
}
