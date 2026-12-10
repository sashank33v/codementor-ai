package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const authenticatedUserKey = "authenticated_user"
const authenticatedSessionKey = "authenticated_session"

func RequireAuth(
	pool *pgxpool.Pool,
	tokens *TokenManager,
) gin.HandlerFunc {

	return func(c *gin.Context) {

		c.Header("Cache-Control", "no-store")

		reject := func() {
			c.Header("WWW-Authenticate", "Bearer")

			c.AbortWithStatusJSON(
				http.StatusUnauthorized,
				gin.H{"error": "authentication required"},
			)
		}

		// 1. Extract Authorization header.
		headers := c.Request.Header.Values("Authorization")

		if len(headers) != 1 {
			reject()
			return
		}

		parts := strings.Fields(headers[0])

		if len(parts) != 2 ||
			!strings.EqualFold(parts[0], "Bearer") {

			reject()
			return
		}

		// 2. Verify JWT and extract user UUID.
		userID, sessionID, err := tokens.VerifySession(parts[1])

		if err != nil {
			reject()
			return
		}

		// 3. Verify current account status.
		ctx, cancel := context.WithTimeout(
			c.Request.Context(),
			3*time.Second,
		)

		defer cancel()

		var user User

		err = pool.QueryRow(ctx, `
			SELECT id::text,
			       display_name,
			       COALESCE(email, ''),
			       created_at
			FROM users
			WHERE id = $1::uuid
			  AND is_active = TRUE
              AND EXISTS (
                  SELECT 1 FROM auth_sessions s
                  WHERE s.id = $2::uuid AND s.user_id = users.id
                    AND s.revoked_at IS NULL AND s.expires_at > NOW()
              )
        `, userID, sessionID).Scan(
			&user.ID,
			&user.DisplayName,
			&user.Email,
			&user.CreatedAt,
		)

		if errors.Is(err, pgx.ErrNoRows) {
			reject()
			return
		}

		if err != nil {
			c.AbortWithStatusJSON(
				http.StatusServiceUnavailable,
				gin.H{
					"error": "authentication service unavailable",
				},
			)
			return
		}

		// 4. Store authenticated user in Gin context.
		c.Set(authenticatedUserKey, user)
		c.Set(authenticatedSessionKey, sessionID)

		// 5. Continue to the protected handler.
		c.Next()
	}
}

// Retrieve authenticated user from Gin context.
func CurrentUser(c *gin.Context) (User, bool) {

	value, exists := c.Get(authenticatedUserKey)

	if !exists {
		return User{}, false
	}

	user, ok := value.(User)

	return user, ok
}
