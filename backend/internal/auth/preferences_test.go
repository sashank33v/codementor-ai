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

func TestPreferencesIntegration(t *testing.T) {

	dsn := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")

	if dsn == "" {
		t.Skip("integration database not configured")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 30*time.Second,
	)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)

	if err != nil {
		t.Fatal("database connection failed")
	}

	t.Cleanup(pool.Close)

	var dbName string

	err = pool.QueryRow(ctx,
		"SELECT current_database()",
	).Scan(&dbName)

	if err != nil || dbName != "codementor_ai" {
		t.Fatal("unexpected integration database")
	}

	gin.SetMode(gin.TestMode)

	manager := testTokenManager(t)
	router := gin.New()

	RegisterRoutes(router, pool)
	RegisterProtectedRoutes(router, pool, manager)
	RegisterUserRoutes(router, pool, manager)

	createAccount := func() (User, string) {

		email := fmt.Sprintf(
			"preferences-test-%d@example.com",
			time.Now().UnixNano(),
		)

		t.Cleanup(func() {

			cleanupCtx, cancel := context.WithTimeout(
				context.Background(), 5*time.Second,
			)
			defer cancel()

			_, err := pool.Exec(cleanupCtx,
				"DELETE FROM users WHERE email = $1",
				email,
			)

			if err != nil {
				t.Error("test account cleanup failed")
			}
		})

		body, _ := json.Marshal(RegisterRequest{
			DisplayName: "Preferences Test",
			Email:       email,
			Password:    "Example-Strong-Password-123",
		})

		response := registrationRequest(router, string(body))

		if response.Code != http.StatusCreated {
			t.Fatal("registration failed")
		}

		var result struct {
			User User `json:"user"`
		}

		if err := json.Unmarshal(
			response.Body.Bytes(), &result,
		); err != nil || result.User.ID == "" {
			t.Fatal("invalid registration response")
		}

		pair, err := createSession(ctx, pool, manager, result.User.ID)

		if err != nil {
			t.Fatal("token issuance failed")
		}

		return result.User, pair.AccessToken
	}

	_, tokenA := createAccount()
	userB, tokenB := createAccount()

	request := func(
		method, path, token, body string,
	) *httptest.ResponseRecorder {

		req := httptest.NewRequest(
			method, path, strings.NewReader(body),
		)

		req.Header.Set("Content-Type", "application/json")

		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}

		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)

		return response
	}

	const profilePath = "/api/v1/users/me"
	const preferencesPath = profilePath + "/preferences"

	readPreferences := func(token string) Preferences {

		response := request(
			http.MethodGet, preferencesPath, token, "",
		)

		if response.Code != 200 {
			t.Fatalf("preferences lookup failed: %d", response.Code)
		}

		var result struct {
			Preferences Preferences `json:"preferences"`
		}

		if err := json.Unmarshal(
			response.Body.Bytes(), &result,
		); err != nil {
			t.Fatal("invalid preferences response")
		}

		return result.Preferences
	}

	var goID int32

	err = pool.QueryRow(ctx, `
		SELECT id
		FROM programming_languages
		WHERE slug = 'go' AND is_active = TRUE
	`).Scan(&goID)

	if err != nil {
		t.Fatal("Go language not found")
	}

	t.Run("DefaultPreferences", func(t *testing.T) {

		p := readPreferences(tokenA)

		if p.PreferredLanguageID != nil ||
			p.ExplanationLanguage != "english" ||
			p.PreferredDifficulty != "easy" ||
			p.PreferredPracticeMode != "guided" {

			t.Fatal("incorrect default preferences")
		}
	})

	t.Run("UpdateAllPreferences", func(t *testing.T) {

		body := fmt.Sprintf(`{
			"preferred_language_id": %d,
			"explanation_language": "telgish",
			"preferred_difficulty": "medium",
			"preferred_practice_mode": "strict"
		}`, goID)

		response := request(
			http.MethodPatch, preferencesPath, tokenA, body,
		)

		if response.Code != 200 {
			t.Fatalf("update failed: %d", response.Code)
		}

		p := readPreferences(tokenA)

		if p.PreferredLanguageID == nil ||
			*p.PreferredLanguageID != goID ||
			p.ExplanationLanguage != "telgish" ||
			p.PreferredDifficulty != "medium" ||
			p.PreferredPracticeMode != "strict" {

			t.Fatal("preferences not persisted")
		}
	})

	t.Run("PartialUpdate", func(t *testing.T) {

		response := request(
			http.MethodPatch, preferencesPath, tokenA,
			`{"preferred_difficulty":"hard"}`,
		)

		if response.Code != 200 {
			t.Fatal("partial update failed")
		}

		p := readPreferences(tokenA)

		if p.PreferredDifficulty != "hard" ||
			p.ExplanationLanguage != "telgish" ||
			p.PreferredPracticeMode != "strict" ||
			p.PreferredLanguageID == nil ||
			*p.PreferredLanguageID != goID {

			t.Fatal("unspecified preferences changed")
		}
	})

	t.Run("ClearPreferredLanguage", func(t *testing.T) {

		response := request(
			http.MethodPatch, preferencesPath, tokenA,
			`{"preferred_language_id":null}`,
		)

		if response.Code != 200 ||
			readPreferences(tokenA).PreferredLanguageID != nil {

			t.Fatal("language selection not cleared")
		}
	})

	t.Run("InvalidPreferences", func(t *testing.T) {

		tests := []string{
			`{}`,
			`invalid-json`,
			`{"preferred_difficulty":"expert"}`,
			`{"preferred_practice_mode":"unknown"}`,
			`{"explanation_language":null}`,
			`{"explanation_language":"unknown"}`,
			`{"preferred_language_id":-1}`,
			`{"preferred_language_id":2147483647}`,
			`{"preferred_language_id":"go"}`,
			`{"user_id":"` + userB.ID + `"}`,
		}

		for _, body := range tests {

			response := request(
				http.MethodPatch, preferencesPath, tokenA, body,
			)

			if response.Code != 400 {
				t.Fatalf("invalid preference accepted: %d", response.Code)
			}
		}

		p := readPreferences(tokenA)

		if p.PreferredDifficulty != "hard" ||
			p.ExplanationLanguage != "telgish" ||
			p.PreferredPracticeMode != "strict" ||
			p.PreferredLanguageID != nil {
			t.Fatal("invalid requests modified preferences")
		}
	})

	t.Run("UpdateProfile", func(t *testing.T) {

		response := request(
			http.MethodPatch, profilePath, tokenA,
			`{"display_name":"Updated Learner"}`,
		)

		if response.Code != 200 {
			t.Fatal("profile update failed")
		}

		profile := profileRequest(router, "Bearer "+tokenA)

		var result struct {
			User User `json:"user"`
		}

		if profile.Code != 200 ||
			json.Unmarshal(profile.Body.Bytes(), &result) != nil ||
			result.User.DisplayName != "Updated Learner" {

			t.Fatal("profile change not persisted")
		}
	})

	t.Run("RejectProtectedFieldUpdates", func(t *testing.T) {

		for _, body := range []string{
			`{"email":"another@example.com"}`,
			`{"is_active":false}`,
			`{"display_name":""}`,
			`{"display_name":null}`,
			`{"display_name":"Test","user_id":"` + userB.ID + `"}`,
		} {

			response := request(
				http.MethodPatch, profilePath, tokenA, body,
			)

			if response.Code != 400 {
				t.Fatal("invalid profile update accepted")
			}
		}
	})

	t.Run("UserIsolation", func(t *testing.T) {

		p := readPreferences(tokenB)

		if p.PreferredDifficulty != "easy" ||
			p.ExplanationLanguage != "english" ||
			p.PreferredPracticeMode != "guided" ||
			p.PreferredLanguageID != nil {

			t.Fatal("another user's preferences were modified")
		}

		profile := profileRequest(router, "Bearer "+tokenB)

		var result struct {
			User User `json:"user"`
		}

		if profile.Code != 200 ||
			json.Unmarshal(profile.Body.Bytes(), &result) != nil ||
			result.User.DisplayName != userB.DisplayName {

			t.Fatal("another user's profile was modified")
		}
	})

	t.Run("UnauthorizedRequests", func(t *testing.T) {

		tests := []struct {
			method string
			path   string
			body   string
		}{
			{"GET", preferencesPath, ""},
			{"PATCH", preferencesPath, `{"preferred_difficulty":"hard"}`},
			{"PATCH", profilePath, `{"display_name":"Unauthorized"}`},
		}

		for _, tt := range tests {

			response := request(
				tt.method, tt.path, "", tt.body,
			)

			if response.Code != 401 {
				t.Fatal("unauthorized request accepted")
			}
		}
	})

	t.Run("LanguageCatalog", func(t *testing.T) {

		response := request(
			http.MethodGet, "/api/v1/languages", "", "",
		)

		var result struct {
			Languages []Language `json:"languages"`
			Total     int        `json:"total"`
		}

		if response.Code != 200 ||
			json.Unmarshal(response.Body.Bytes(), &result) != nil ||
			result.Total != 15 ||
			len(result.Languages) != 15 {

			t.Fatal("invalid language catalog")
		}

		for _, language := range result.Languages {

			if language.TestingEnabled && !language.ExecutionEnabled {
				t.Fatal("invalid language capability")
			}
		}
	})
}
