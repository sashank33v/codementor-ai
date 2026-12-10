package auth

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func RegisterProtectedRoutes(
	router *gin.Engine,
	pool *pgxpool.Pool,
	tokens *TokenManager,
) {

	protected := router.Group("/api/v1/auth")

	protected.Use(RequireAuth(pool, tokens))

	protected.GET("/me", GetMe)
}

func GetMe(c *gin.Context) {

	user, ok := CurrentUser(c)

	if !ok {
		c.JSON(
			http.StatusUnauthorized,
			gin.H{"error": "authentication required"},
		)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"user": user,
	})
}
