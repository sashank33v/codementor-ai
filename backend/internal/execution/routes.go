package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
	client "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
)

type usage struct {
	start  time.Time
	count  int
	active bool
}
type limiter struct {
	mu     sync.Mutex
	users  map[string]usage
	active int
	now    func() time.Time
}

func newLimiter() *limiter { return &limiter{users: make(map[string]usage), now: time.Now} }
func (l *limiter) acquire(id string) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if l.active >= 2 {
		return nil, false
	}
	for key, u := range l.users {
		if !u.active && now.Sub(u.start) >= time.Minute {
			delete(l.users, key)
		}
	}
	u, exists := l.users[id]
	if !exists && len(l.users) >= 4096 {
		return nil, false
	}
	if u.active {
		return nil, false
	}
	if !exists || now.Sub(u.start) >= time.Minute {
		u = usage{start: now}
	}
	if u.count >= 12 {
		return nil, false
	}
	u.count++
	u.active = true
	l.users[id] = u
	l.active++
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		u := l.users[id]
		u.active = false
		l.users[id] = u
		l.active--
	}, true
}

type API struct {
	pool          *pgxpool.Pool
	runner        Runner
	cloud         *client.OnlineCompiler
	cloudPractice *CloudPracticeRunner
	limits        *limiter
}

func NewAPI(pool *pgxpool.Pool, runner Runner) *API {
	return &API{pool: pool, runner: runner, limits: newLimiter()}
}

// EnableCloudPlayground does not grant the hosted provider access to hidden tests,
// question validation, or review verification.
func (a *API) EnableCloudPlayground(cloud *client.OnlineCompiler) { a.cloud = cloud }
func (a *API) RegisterRoutes(router *gin.Engine, tokens *auth.TokenManager) {
	g := router.Group("/api/v1/execution")
	g.Use(auth.RequireAuth(a.pool, tokens))
	g.GET("/ready", a.ready)
	g.POST("/run", a.run)
	g.POST("/submissions", a.submit)
	g.GET("/submissions/:id", a.getSubmission)
	g.GET("/sessions/:id/submission", a.getSessionSubmission)
	a.registerPractice(router, tokens)
}
func fail(c *gin.Context, status int, message string) { c.JSON(status, gin.H{"error": message}) }
func engineError(c *gin.Context, err error) {
	if errors.Is(err, client.ErrBusy) {
		c.Header("Retry-After", "1")
		fail(c, 429, "execution service busy")
		return
	}
	if errors.Is(err, client.ErrInvalid) || errors.Is(err, ErrInvalidCases) {
		fail(c, 400, "invalid execution or test configuration")
		return
	}
	fail(c, 503, "execution service unavailable")
}
func decodeRequest(c *gin.Context, out any) bool {
	if c.ContentType() != "application/json" {
		fail(c, 415, "application/json required")
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, client.MaxBody)
	d := json.NewDecoder(c.Request.Body)
	d.DisallowUnknownFields()
	err := d.Decode(out)
	if err == nil {
		if trailing := d.Decode(new(any)); trailing != io.EOF {
			if trailing == nil {
				err = errors.New("trailing JSON")
			} else {
				err = trailing
			}
		}
	}
	if err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			fail(c, 413, "request too large")
		} else {
			fail(c, 400, "invalid request")
		}
		return false
	}
	return true
}
func (a *API) admit(c *gin.Context) (auth.User, func(), bool) {
	return a.admitWithRunner(c, a.runner != nil)
}
func (a *API) admitWithRunner(c *gin.Context, enabled bool) (auth.User, func(), bool) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return u, nil, false
	}
	if !enabled {
		fail(c, 503, "execution disabled")
		return u, nil, false
	}
	release, ok := a.limits.acquire(u.ID)
	if !ok {
		c.Header("Retry-After", "1")
		fail(c, 429, "execution capacity exceeded")
		return u, nil, false
	}
	return u, release, true
}
func (a *API) ready(c *gin.Context) {
	_, release, ok := a.admit(c)
	if !ok {
		return
	}
	defer release()
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if err := a.runner.Ready(ctx); err != nil {
		engineError(c, err)
		return
	}
	c.JSON(200, gin.H{"status": "ready", "service": "codementor-execution"})
}
func (a *API) run(c *gin.Context) {
	_, release, ok := a.admitWithRunner(c, a.runner != nil || a.cloud != nil)
	if !ok {
		return
	}
	defer release()
	var req struct {
		Language     string `json:"language"`
		Source       string `json:"source_code"`
		Stdin        string `json:"stdin"`
		CloudConsent bool   `json:"cloud_execution_consent"`
	}
	if !decodeRequest(c, &req) {
		return
	}
	r := client.Request{Language: req.Language, SourceCode: req.Source, Stdin: req.Stdin, TimeoutMS: 5000, MemoryMB: 256}
	if client.Validate(r) != nil {
		fail(c, 400, "invalid execution request")
		return
	}
	// A strict practice session must not use the free-run endpoint.
	u, _ := auth.CurrentUser(c)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	var strict bool
	err := a.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM practice_sessions WHERE user_id=$1::uuid AND mode='strict' AND status='active' AND expires_at>NOW())`, u.ID).Scan(&strict)
	cancel()
	if err != nil {
		fail(c, 503, "execution unavailable")
		return
	}
	if strict {
		fail(c, 409, "free execution disabled during strict practice")
		return
	}
	var result client.Result
	if a.runner != nil {
		result, err = a.runner.Execute(c.Request.Context(), r)
	} else {
		if !req.CloudConsent {
			fail(c, 400, "Cloud execution requires consent to external code and input processing.")
			return
		}
		result, err = a.cloud.Execute(c.Request.Context(), r)
	}
	if err != nil {
		engineError(c, err)
		return
	}
	c.JSON(200, result)
}
func validSource(source string) bool {
	return strings.TrimSpace(source) != "" && len(source) <= 65536 && !strings.ContainsRune(source, 0)
}
