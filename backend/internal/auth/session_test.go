package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestRefreshTokenDigest(t *testing.T) {
	raw, digest, err := newRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	check, ok := refreshDigest(raw)
	if !ok || string(check) != string(digest) || len(digest) != 32 {
		t.Fatal("invalid digest")
	}
	other, _, err := newRefreshToken()
	if err != nil || raw == other {
		t.Fatal("random tokens not unique")
	}
	for _, invalid := range []string{"", "invalid", strings.Repeat("!", 43), raw + "x"} {
		if _, ok := refreshDigest(invalid); ok {
			t.Fatal("invalid token accepted")
		}
	}
}

func TestFixedLimiter(t *testing.T) {
	limiter := newFixedLimiter(2, 2)
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	if !limiter.allow("a", now) || !limiter.allow("a", now) || limiter.allow("a", now) {
		t.Fatal("request limit failed")
	}
	if !limiter.allow("b", now) || limiter.allow("c", now) {
		t.Fatal("bounded capacity failed")
	}
	if !limiter.allow("a", now.Add(time.Minute)) || !limiter.allow("c", now.Add(time.Minute)) {
		t.Fatal("window reset failed")
	}
}

func TestAuthRateLimitHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	if err := router.SetTrustedProxies(nil); err != nil {
		t.Fatal(err)
	}
	router.Use(authRateLimitAt(func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) }))
	router.POST("/api/v1/auth/login", func(c *gin.Context) { c.Status(200) })
	for i := 0; i < 11; i++ {
		req := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		req.RemoteAddr = "192.0.2.1:12345"
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i+1))
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		expected := 200
		if i == 10 {
			expected = 429
		}
		if res.Code != expected || (expected == 429 && res.Header().Get("Retry-After") == "") {
			t.Fatalf("request %d: expected %d got %d", i, expected, res.Code)
		}
	}
}

func TestSessionIntegration(t *testing.T) {
	dsn := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("integration database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal("database connection failed")
	}
	t.Cleanup(pool.Close)
	var name string
	if err := pool.QueryRow(ctx, "SELECT current_database()").Scan(&name); err != nil || name != "codementor_ai" {
		t.Fatal("unexpected integration database")
	}
	email := fmt.Sprintf("session-test-%d@example.com", time.Now().UnixNano())
	password := "Example-Strong-Password-123"
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanup, "DELETE FROM users WHERE email = $1", email); err != nil {
			t.Error("test user cleanup failed")
		}
	})
	manager := testTokenManager(t)
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRoutes(router, pool)
	if err := RegisterLoginRoutes(router, pool, manager); err != nil {
		t.Fatal(err)
	}
	RegisterProtectedRoutes(router, pool, manager)
	RegisterSessionRoutes(router, pool, manager)
	body, _ := json.Marshal(RegisterRequest{DisplayName: "Session Test", Email: email, Password: password})
	if response := registrationRequest(router, string(body)); response.Code != 201 {
		t.Fatalf("registration: %d", response.Code)
	}
	request := func(path, access string, data any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(data)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/"+path, strings.NewReader(string(raw)))
		req.Header.Set("Content-Type", "application/json")
		if access != "" {
			req.Header.Set("Authorization", "Bearer "+access)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	pairFrom := func(res *httptest.ResponseRecorder) tokenPair {
		t.Helper()
		var pair tokenPair
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &pair) != nil || pair.RefreshToken == "" || pair.AccessToken == "" {
			t.Fatalf("invalid token response: %d", res.Code)
		}
		return pair
	}
	login := func() tokenPair {
		return pairFrom(request("login", "", LoginRequest{Email: email, Password: password}))
	}
	refresh := func(raw string) *httptest.ResponseRecorder {
		return request("refresh", "", map[string]string{"refresh_token": raw})
	}
	accessStatus := func(raw string) int { return profileRequest(router, "Bearer "+raw).Code }

	first := login()
	second := login()
	if accessStatus(first.AccessToken) != 200 || accessStatus(second.AccessToken) != 200 {
		t.Fatal("login session unavailable")
	}
	uid, sid, err := manager.VerifySession(first.AccessToken)
	if err != nil || uid == "" || sid == "" {
		t.Fatal("missing session claims")
	}
	digest, _ := refreshDigest(first.RefreshToken)
	var stored []byte
	if err := pool.QueryRow(ctx, "SELECT token_hash FROM auth_refresh_tokens WHERE session_id=$1::uuid", sid).Scan(&stored); err != nil || string(stored) != string(digest) || string(stored) == first.RefreshToken {
		t.Fatal("refresh digest storage failed")
	}
	rotated := pairFrom(refresh(first.RefreshToken))
	if rotated.RefreshToken == first.RefreshToken || rotated.AccessToken == first.AccessToken || accessStatus(rotated.AccessToken) != 200 {
		t.Fatal("rotation failed")
	}
	if refresh(first.RefreshToken).Code != 401 || accessStatus(rotated.AccessToken) != 401 || refresh(rotated.RefreshToken).Code != 401 {
		t.Fatal("replay did not revoke token family")
	}
	if accessStatus(second.AccessToken) != 200 {
		t.Fatal("unrelated session revoked")
	}
	if request("logout", second.AccessToken, nil).Code != 204 || accessStatus(second.AccessToken) != 401 || refresh(second.RefreshToken).Code != 401 {
		t.Fatal("logout did not revoke session")
	}

	expired := login()
	_, expiredSID, err := manager.VerifySession(expired.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "UPDATE auth_sessions SET created_at=NOW()-INTERVAL '2 days', expires_at=NOW()-INTERVAL '1 day' WHERE id=$1::uuid", expiredSID); err != nil {
		t.Fatal("expiration setup failed")
	}
	if accessStatus(expired.AccessToken) != 401 || refresh(expired.RefreshToken).Code != 401 {
		t.Fatal("expired session accepted")
	}

	concurrent := login()
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := rotateSession(ctx, pool, manager, concurrent.RefreshToken)
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	successes, replays := 0, 0
	for err := range results {
		if err == nil {
			successes++
		} else if errors.Is(err, errInvalidSession) {
			replays++
		} else {
			t.Fatalf("concurrent refresh failed: %v", err)
		}
	}
	if successes != 1 || replays != 1 || accessStatus(concurrent.AccessToken) != 401 {
		t.Fatal("concurrent replay protection failed")
	}
}
