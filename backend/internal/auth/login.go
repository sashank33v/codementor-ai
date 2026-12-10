package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Shared limit for expensive registration and login operations.
var passwordSlots = make(chan struct{}, 4)

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func RegisterLoginRoutes(
	router *gin.Engine,
	pool *pgxpool.Pool,
	tokens *TokenManager,
) error {

	// Dummy hash reduces timing differences for unknown users.
	dummyHash, err := HashPassword(
		"dummy-password-not-a-user",
	)

	if err != nil {
		return errors.New("login initialization failed")
	}

	accountLimiter := newFixedLimiter(10, 10000)
	router.POST("/api/v1/auth/login", func(c *gin.Context) {

		c.Header("Cache-Control", "no-store")

		c.Request.Body = http.MaxBytesReader(
			c.Writer,
			c.Request.Body,
			8*1024,
		)

		decoder := json.NewDecoder(c.Request.Body)
		decoder.DisallowUnknownFields()

		var req LoginRequest

		if err := decoder.Decode(&req); err != nil {

			var sizeErr *http.MaxBytesError

			if errors.As(err, &sizeErr) {
				c.JSON(http.StatusRequestEntityTooLarge,
					gin.H{"error": "request too large"})
				return
			}

			c.JSON(http.StatusBadRequest,
				gin.H{"error": "invalid request"})
			return
		}

		if err := decoder.Decode(new(any)); err != io.EOF {
			c.JSON(http.StatusBadRequest,
				gin.H{"error": "invalid request"})
			return
		}

		reject := func() {
			c.JSON(http.StatusUnauthorized,
				gin.H{"error": "invalid email or password"})
		}

		// Reuse the registration credential validation policy.
		input := RegisterRequest{
			DisplayName: "login",
			Email:       req.Email,
			Password:    req.Password,
		}

		if normalizeRegistration(&input) != nil {
			reject()
			return
		}

		if !accountLimiter.allow(input.Email, time.Now()) {
			rejectRateLimit(c)
			return
		}

		select {
		case passwordSlots <- struct{}{}:
			defer func() { <-passwordSlots }()
		default:
			c.Header("Retry-After", "1")
			c.JSON(http.StatusTooManyRequests,
				gin.H{"error": "server busy, retry later"})
			return
		}

		ctx, cancel := context.WithTimeout(
			c.Request.Context(),
			5*time.Second,
		)

		defer cancel()

		var user User
		var storedHash sql.NullString
		var active bool

		err := pool.QueryRow(ctx, `
			SELECT id::text,
			       display_name,
			       email,
			       password_hash,
			       is_active,
			       created_at
			FROM users
			WHERE LOWER(email) = $1
		`, input.Email).Scan(
			&user.ID,
			&user.DisplayName,
			&user.Email,
			&storedHash,
			&active,
			&user.CreatedAt,
		)

		found := err == nil

		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusInternalServerError,
				gin.H{"error": "login failed"})
			return
		}

		hash := dummyHash

		if found && storedHash.Valid {
			hash = storedHash.String
		}

		// Perform password verification even for unknown accounts.
		validPassword := VerifyPassword(req.Password, hash)

		if !found || !active ||
			!storedHash.Valid || !validPassword {

			reject()
			return
		}

		pair, err := createSession(ctx, pool, tokens, user.ID)

		if err != nil {
			c.JSON(http.StatusInternalServerError,
				gin.H{"error": "login failed"})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"message":       "login successful",
			"access_token":  pair.AccessToken,
			"refresh_token": pair.RefreshToken,
			"token_type":    pair.TokenType,
			"expires_in":    pair.ExpiresIn,
			"user":          user,
		})
	})

	return nil
}
