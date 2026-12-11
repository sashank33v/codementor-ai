package progress

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
)

//go:embed heatmap.sql
var heatmapSQL string

// heatmap returns only the authenticated user's completed learning activity.
// A completed practice submission contributes once; accepted is a subset.
func (a *API) heatmap(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(401, gin.H{"error": "authentication required"})
		return
	}
	// Fixed, bounded 365-day calendar. No caller-supplied user or date filters.
	if c.Request.URL.RawQuery != "" {
		fail(c, ErrInvalid)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	var b []byte
	err := a.pool.QueryRow(ctx, heatmapSQL, u.ID).Scan(&b)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrStrict
	}
	if err != nil {
		fail(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Data(200, "application/json", b)
}
