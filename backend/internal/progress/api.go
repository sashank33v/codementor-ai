package progress

import (
	"context"
	_ "embed"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
)

//go:embed dashboard.sql
var dashboardSQL string

type API struct{ pool *pgxpool.Pool }

func NewAPI(pool *pgxpool.Pool) *API { return &API{pool: pool} }
func (a *API) RegisterRoutes(router *gin.Engine, tokens *auth.TokenManager) {
	g := router.Group("/api/v1/progress", auth.RequireAuth(a.pool, tokens))
	g.GET("/dashboard", a.dashboard)
	g.GET("/heatmap", a.heatmap)
	g.PATCH("/mistakes", a.updateMistake)
}
func (a *API) read(ctx context.Context, user string, f Filter) ([]byte, error) {
	var b []byte
	e := a.pool.QueryRow(ctx, dashboardSQL, user, f.Days, f.Language).Scan(&b)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, ErrStrict
	}
	return b, e
}
func fail(c *gin.Context, e error) {
	switch {
	case errors.Is(e, ErrStrict):
		c.JSON(409, gin.H{"error": "progress disabled during strict practice"})
	case errors.Is(e, ErrInvalid):
		c.JSON(400, gin.H{"error": "invalid progress filter or mistake state"})
	case errors.Is(e, pgx.ErrNoRows):
		c.JSON(404, gin.H{"error": "observed mistake not found"})
	default:
		c.JSON(503, gin.H{"error": "progress unavailable"})
	}
}
func (a *API) dashboard(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(401, gin.H{"error": "authentication required"})
		return
	}
	f, e := ParseFilter(c.Request.URL.RawQuery)
	if e != nil {
		fail(c, e)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	b, e := a.read(ctx, u.ID, f)
	if e != nil {
		fail(c, e)
		return
	}
	c.Data(200, "application/json", b)
}

// Mark a previously observed verdict group as a self-reported learning state.
// Counts are derived from source rows; no counter increments or AI calls.
func (a *API) mark(ctx context.Context, user string, r StateRequest) ([]byte, error) {
	if e := r.Validate(); e != nil {
		return nil, e
	}
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201885,hashtext($1))`, user); e != nil {
		return nil, e
	}
	var strict bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>clock_timestamp()))`, user).Scan(&strict); e != nil {
		return nil, e
	}
	if strict {
		return nil, ErrStrict
	}
	var b []byte
	e = tx.QueryRow(ctx, `WITH observed AS (
 SELECT q.language_id,count(*)::int AS occurrences,min(b.completed_at) AS first_seen,max(b.completed_at) AS last_seen
 FROM submissions b JOIN practice_sessions s ON s.id=b.session_id AND s.user_id=b.user_id AND s.question_id=b.question_id AND s.f8_managed
 JOIN questions q ON q.id=b.question_id AND q.requested_by=b.user_id JOIN programming_languages l ON l.id=q.language_id
 WHERE b.user_id=$1::text::uuid AND b.status='completed' AND b.completed_at<=now() AND l.slug=$2::text AND q.topic=$3::text AND b.verdict=$4::text GROUP BY q.language_id
 ), saved AS (
 INSERT INTO mistake_notebook(user_id,language_id,topic,mistake_key,title,description,occurrence_count,status,first_seen_at,last_seen_at,resolved_at)
 SELECT $1::text::uuid,language_id,$3::text,'f10:'||$3::text||':'||$4::text,replace($4::text,'_',' '),'Observed final practice verdict; status is self-reported.',occurrences,$5::varchar,first_seen,last_seen,CASE WHEN $5::varchar='resolved' THEN now() ELSE NULL END FROM observed WHERE true
 ON CONFLICT(user_id,language_id,mistake_key) DO UPDATE SET occurrence_count=excluded.occurrence_count,status=excluded.status,first_seen_at=excluded.first_seen_at,last_seen_at=excluded.last_seen_at,resolved_at=excluded.resolved_at
 RETURNING id,topic,status,occurrence_count,first_seen_at,last_seen_at,resolved_at
 ) SELECT to_jsonb(saved)||jsonb_build_object('language',$2::text,'verdict',$4::text,'self_reported',true) FROM saved`, user, r.Language, r.Topic, r.Verdict, r.Status).Scan(&b)
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return nil, e
	}
	return b, nil
}
func (a *API) updateMistake(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(401, gin.H{"error": "authentication required"})
		return
	}
	if c.ContentType() != "application/json" {
		c.JSON(415, gin.H{"error": "application/json required"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2048)
	r, e := decodeState(c.Request.Body)
	if e != nil {
		fail(c, e)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	b, e := a.mark(ctx, u.ID, r)
	if e != nil {
		fail(c, e)
		return
	}
	c.Data(200, "application/json", b)
}
