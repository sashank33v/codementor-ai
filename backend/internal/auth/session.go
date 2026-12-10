package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errInvalidSession = errors.New("invalid session")

type tokenPair struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
}

// Only the SHA-256 digest of a uniformly random 256-bit token is persisted.
func newRefreshToken() (string, []byte, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	return token, digest[:], nil
}

func refreshDigest(token string) ([]byte, bool) {
	if len(token) != 43 {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != 32 {
		return nil, false
	}
	digest := sha256.Sum256([]byte(token))
	return digest[:], true
}

func issuePair(ctx context.Context, tx pgx.Tx, tokens *TokenManager, userID, sessionID string) (tokenPair, error) {
	refresh, digest, err := newRefreshToken()
	if err != nil {
		return tokenPair{}, err
	}
	access, err := tokens.Issue(userID, sessionID)
	if err != nil {
		return tokenPair{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO auth_refresh_tokens (token_hash, session_id) VALUES ($1, $2::uuid)`, digest, sessionID)
	if err != nil {
		return tokenPair{}, err
	}
	return tokenPair{AccessToken: access, RefreshToken: refresh, TokenType: "Bearer", ExpiresIn: int(AccessTokenTTL.Seconds())}, nil
}

func createSession(ctx context.Context, pool *pgxpool.Pool, tokens *TokenManager, userID string) (tokenPair, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return tokenPair{}, err
	}
	defer tx.Rollback(ctx)
	var sessionID string
	err = tx.QueryRow(ctx, `INSERT INTO auth_sessions (user_id, expires_at)
        SELECT id, NOW() + INTERVAL '7 days' FROM users
        WHERE id = $1::uuid AND is_active = TRUE
        RETURNING id::text`, userID).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return tokenPair{}, errInvalidSession
	}
	if err != nil {
		return tokenPair{}, err
	}
	pair, err := issuePair(ctx, tx, tokens, userID, sessionID)
	if err != nil {
		return tokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return tokenPair{}, err
	}
	return pair, nil
}

func rotateSession(ctx context.Context, pool *pgxpool.Pool, tokens *TokenManager, raw string) (tokenPair, error) {
	digest, ok := refreshDigest(raw)
	if !ok {
		return tokenPair{}, errInvalidSession
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return tokenPair{}, err
	}
	defer tx.Rollback(ctx)

	var sessionID, userID string
	// Find the family, then lock its session row to serialize every rotation.
	err = tx.QueryRow(ctx, `SELECT session_id::text FROM auth_refresh_tokens WHERE token_hash = $1`, digest).Scan(&sessionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return tokenPair{}, errInvalidSession
	}
	if err != nil {
		return tokenPair{}, err
	}

	var active bool
	err = tx.QueryRow(ctx, `SELECT s.user_id::text,
        (s.revoked_at IS NULL AND s.expires_at > clock_timestamp() AND u.is_active)
        FROM auth_sessions s JOIN users u ON u.id = s.user_id
        WHERE s.id = $1::uuid FOR UPDATE OF s`, sessionID).Scan(&userID, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return tokenPair{}, errInvalidSession
	}
	if err != nil {
		return tokenPair{}, err
	}
	if !active {
		return tokenPair{}, errInvalidSession
	}

	// Read token state AFTER obtaining the family lock (READ COMMITTED).
	var used bool
	err = tx.QueryRow(ctx, `SELECT used_at IS NOT NULL FROM auth_refresh_tokens WHERE token_hash = $1 AND session_id = $2::uuid`, digest, sessionID).Scan(&used)
	if errors.Is(err, pgx.ErrNoRows) {
		return tokenPair{}, errInvalidSession
	}
	if err != nil {
		return tokenPair{}, err
	}
	if used {
		// Replaying any previously used token invalidates the whole family.
		_, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at = clock_timestamp() WHERE id = $1::uuid`, sessionID)
		if err != nil {
			return tokenPair{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return tokenPair{}, err
		}
		return tokenPair{}, errInvalidSession
	}
	_, err = tx.Exec(ctx, `UPDATE auth_refresh_tokens SET used_at = clock_timestamp() WHERE token_hash = $1`, digest)
	if err != nil {
		return tokenPair{}, err
	}
	pair, err := issuePair(ctx, tx, tokens, userID, sessionID)
	if err != nil {
		return tokenPair{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return tokenPair{}, err
	}
	return pair, nil
}

func RegisterSessionRoutes(router *gin.Engine, pool *pgxpool.Pool, tokens *TokenManager) {
	router.POST("/api/v1/auth/refresh", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		fields, ok := decodePatch(c)
		if !ok {
			return
		}
		var raw string
		value, exists := fields["refresh_token"]
		if len(fields) != 1 || !exists || json.Unmarshal(value, &raw) != nil || raw == "" {
			apiError(c, http.StatusBadRequest, "invalid refresh request")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		pair, err := rotateSession(ctx, pool, tokens, raw)
		if errors.Is(err, errInvalidSession) {
			apiError(c, http.StatusUnauthorized, "invalid refresh token")
			return
		}
		if err != nil {
			apiError(c, http.StatusServiceUnavailable, "refresh unavailable")
			return
		}
		c.JSON(http.StatusOK, pair)
	})

	router.POST("/api/v1/auth/logout", RequireAuth(pool, tokens), func(c *gin.Context) {
		user, ok := CurrentUser(c)
		sessionID := c.GetString(authenticatedSessionKey)
		if !ok || sessionID == "" {
			apiError(c, 401, "authentication required")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
		defer cancel()
		_, err := pool.Exec(ctx, `UPDATE auth_sessions SET revoked_at = COALESCE(revoked_at, clock_timestamp()) WHERE id = $1::uuid AND user_id = $2::uuid`, sessionID, user.ID)
		if err != nil {
			apiError(c, 503, "logout unavailable")
			return
		}
		c.Status(http.StatusNoContent)
	})
}
