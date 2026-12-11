package githubintegration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
)

type API struct {
	pool  *pgxpool.Pool
	vault *vault
	gh    *ghClient
	slots chan struct{}
}

func NewAPI(pool *pgxpool.Pool, key string) (*API, error) {
	a := &API{pool: pool, gh: newClient(), slots: make(chan struct{}, 2)}
	if key != "" {
		v, e := newVault(key)
		if e != nil {
			return nil, e
		}
		a.vault = v
	}
	return a, nil
}
func (a *API) RegisterRoutes(r *gin.Engine, t *auth.TokenManager) {
	g := r.Group("/api/v1/github", auth.RequireAuth(a.pool, t))
	g.GET("/connection", a.wrap(a.status, false, true))
	g.POST("/connection", a.wrap(a.connect, true, false))
	g.DELETE("/connection", a.wrap(a.disconnect, false, true))
	g.POST("/repositories/sync", a.wrap(a.syncRepos, true, false))
	g.GET("/repositories", a.wrap(a.listRepos, false, false))
	g.GET("/repositories/:id/file", a.wrap(a.importFile, true, false))
	g.POST("/repositories/:id/activity/sync", a.wrap(a.syncActivity, true, false))
	g.GET("/activity", a.wrap(a.activity, false, false))
	g.POST("/publish-jobs", a.wrap(a.preview, true, false))
	g.GET("/publish-jobs", a.wrap(a.listJobs, false, false))
	g.GET("/publish-jobs/:id", a.wrap(a.getJob, false, false))
	g.POST("/publish-jobs/:id/approve", a.approve)
	g.POST("/publish-jobs/:id/cancel", a.wrap(a.cancel, false, false))
}

type handler func(context.Context, pgx.Tx, string, *gin.Context) (int, any, error)

func fail(c *gin.Context, e error) {
	code, msg := 503, "GitHub integration unavailable"
	switch {
	case errors.Is(e, errInvalid):
		code, msg = 400, "invalid GitHub request"
	case errors.Is(e, errStrict):
		code, msg = 409, "GitHub integration disabled during strict practice"
	case errors.Is(e, errConflict):
		code, msg = 409, "GitHub state conflict; inspect current state"
	case errors.Is(e, errDisabled):
		code, msg = 503, "GitHub integration not configured"
	case errors.Is(e, errRate):
		code, msg = 429, "GitHub capacity or rate limit reached"
	case errors.Is(e, pgx.ErrNoRows), errors.Is(e, errMissing):
		code, msg = 404, "GitHub resource not found or inaccessible"
	case errors.Is(e, errRemote):
		code, msg = 502, "GitHub upstream request failed"
	}
	c.JSON(code, gin.H{"error": msg})
}
func (a *API) begin(ctx context.Context, user string, allowStrict bool) (pgx.Tx, error) {
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			tx.Rollback(context.Background())
		}
	}()
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201885,hashtext($1))`, user); e != nil {
		return nil, e
	}
	if !allowStrict {
		var strict bool
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>clock_timestamp()))`, user).Scan(&strict)
		if e != nil {
			return nil, e
		}
		if strict {
			return nil, errStrict
		}
	}
	ok = true
	return tx, nil
}
func (a *API) wrap(h handler, remote, allowStrict bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		u, ok := auth.CurrentUser(c)
		if !ok {
			c.JSON(401, gin.H{"error": "authentication required"})
			return
		}
		if remote {
			if a.vault == nil {
				fail(c, errDisabled)
				return
			}
			select {
			case a.slots <- struct{}{}:
				defer func() { <-a.slots }()
			default:
				fail(c, errRate)
				return
			}
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
		defer cancel()
		tx, e := a.begin(ctx, u.ID, allowStrict)
		if e != nil {
			fail(c, e)
			return
		}
		defer tx.Rollback(context.Background())
		code, body, e := h(ctx, tx, u.ID, c)
		if e != nil {
			fail(c, e)
			return
		}
		if e = tx.Commit(ctx); e != nil {
			fail(c, e)
			return
		}
		c.JSON(code, body)
	}
}
func decode(c *gin.Context, out any) error {
	if c.ContentType() != "application/json" {
		return errInvalid
	}
	b, e := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 8192))
	if e != nil || !utf8.Valid(b) {
		return errInvalid
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return errInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		k, e := d.Token()
		if e != nil {
			return errInvalid
		}
		s, ok := k.(string)
		if !ok || seen[s] {
			return errInvalid
		}
		seen[s] = true
		var v json.RawMessage
		if d.Decode(&v) != nil {
			return errInvalid
		}
	}
	if _, e = d.Token(); e != nil {
		return errInvalid
	}
	if _, e = d.Token(); e != io.EOF {
		return errInvalid
	}
	d = json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil {
		return errInvalid
	}
	return nil
}

type connection struct {
	ID           string
	GitHubID     int64
	Login, Token string
}

func (a *API) conn(ctx context.Context, tx pgx.Tx, user string) (connection, error) {
	var v connection
	if a.vault == nil {
		return v, errDisabled
	}
	var b []byte
	var key string
	e := tx.QueryRow(ctx, `SELECT id::text,github_user_id,github_username,access_token_ciphertext,encryption_key_id FROM github_connections WHERE user_id=$1::text::uuid AND status='active' AND (token_expires_at IS NULL OR token_expires_at>now())`, user).Scan(&v.ID, &v.GitHubID, &v.Login, &b, &key)
	if e != nil {
		return v, e
	}
	v.Token, e = a.vault.open(user, v.GitHubID, b, key)
	return v, e
}
func (a *API) status(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	var b []byte
	e := tx.QueryRow(ctx, `SELECT jsonb_build_object('id',id,'github_username',github_username,'status',status,'connected_at',connected_at,'last_synced_at',last_synced_at) FROM github_connections WHERE user_id=$1::text::uuid`, user).Scan(&b)
	if errors.Is(e, pgx.ErrNoRows) {
		return 200, gin.H{"configured": a.vault != nil, "connection": nil}, nil
	}
	return 200, gin.H{"configured": a.vault != nil, "connection": json.RawMessage(b)}, e
}
func busy(ctx context.Context, tx pgx.Tx, user string) error {
	var b bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM github_publish_jobs WHERE user_id=$1::text::uuid AND status='running' AND updated_at>clock_timestamp()-interval '10 minutes')`, user).Scan(&b)
	if e != nil {
		return e
	}
	if b {
		return errConflict
	}
	return nil
}
func (a *API) connect(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	var r struct {
		Token   string `json:"token"`
		Consent bool   `json:"consent_github_access"`
	}
	if decode(c, &r) != nil || !r.Consent || !tokenRE.MatchString(r.Token) {
		return 0, nil, errInvalid
	}
	if e := busy(ctx, tx, user); e != nil {
		return 0, nil, e
	}
	var gh identity
	if e := a.gh.call(ctx, r.Token, "GET", "/user", nil, &gh); e != nil {
		return 0, nil, e
	}
	if gh.ID <= 0 || !slugRE.MatchString(gh.Login) {
		return 0, nil, errRemote
	}
	ciphertext, e := a.vault.seal(user, gh.ID, r.Token)
	if e != nil {
		return 0, nil, e
	}
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO github_connections(user_id,github_user_id,github_username,access_token_ciphertext,encryption_key_id,status) VALUES($1::text::uuid,$2,$3,$4,$5,'active') ON CONFLICT(user_id) DO UPDATE SET github_username=excluded.github_username,access_token_ciphertext=excluded.access_token_ciphertext,encryption_key_id=excluded.encryption_key_id,status='active',token_expires_at=NULL,updated_at=now() WHERE github_connections.github_user_id=excluded.github_user_id RETURNING id::text`, user, gh.ID, gh.Login, ciphertext, a.vault.id).Scan(&id)
	if errors.Is(e, pgx.ErrNoRows) {
		return 0, nil, errConflict
	}
	if e != nil {
		return 0, nil, e
	}
	_, e = tx.Exec(ctx, `UPDATE github_repositories SET is_active=false WHERE user_id=$1::text::uuid`, user)
	return 201, gin.H{"id": id, "github_username": gh.Login, "status": "active", "resync_required": true}, e
}
func (a *API) disconnect(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	if e := busy(ctx, tx, user); e != nil {
		return 0, nil, e
	}
	_, e := tx.Exec(ctx, `UPDATE github_connections SET status='revoked',access_token_ciphertext=NULL,refresh_token_ciphertext=NULL,encryption_key_id=NULL,updated_at=now() WHERE user_id=$1::text::uuid`, user)
	if e != nil {
		return 0, nil, e
	}
	_, e = tx.Exec(ctx, `UPDATE github_repositories SET is_active=false WHERE user_id=$1::text::uuid`, user)
	if e != nil {
		return 0, nil, e
	}
	_, e = tx.Exec(ctx, `UPDATE github_publish_jobs SET status='cancelled',completed_at=now(),updated_at=now() WHERE user_id=$1::text::uuid AND status='pending_approval'`, user)
	return 200, gin.H{"status": "disconnected", "remote_token_revoked": false}, e
}
func (a *API) syncRepos(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	v, e := a.conn(ctx, tx, user)
	if e != nil {
		return 0, nil, e
	}
	var rs []repository
	e = a.gh.call(ctx, v.Token, "GET", "/user/repos?per_page=100&page=1&sort=updated&direction=desc&affiliation=owner,collaborator,organization_member", nil, &rs)
	if e != nil {
		return 0, nil, e
	}
	if len(rs) > 100 {
		return 0, nil, errRemote
	}
	if _, e = tx.Exec(ctx, `UPDATE github_repositories SET is_active=false WHERE user_id=$1::text::uuid AND connection_id=$2::text::uuid`, user, v.ID); e != nil {
		return 0, nil, e
	}
	count := 0
	for _, r := range rs {
		if !r.valid() || len(r.Language) > 100 {
			continue
		}
		_, e = tx.Exec(ctx, `INSERT INTO github_repositories(connection_id,user_id,github_repository_id,owner_login,repository_name,full_name,repository_url,default_branch,primary_language,is_private,is_archived,is_fork,can_push,is_active,last_synced_at) VALUES($1::text::uuid,$2::text::uuid,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,true,now()) ON CONFLICT(connection_id,github_repository_id) DO UPDATE SET owner_login=excluded.owner_login,repository_name=excluded.repository_name,full_name=excluded.full_name,repository_url=excluded.repository_url,default_branch=excluded.default_branch,primary_language=excluded.primary_language,is_private=excluded.is_private,is_archived=excluded.is_archived,is_fork=excluded.is_fork,can_push=excluded.can_push,is_active=true,last_synced_at=now(),updated_at=now()`, v.ID, user, r.ID, r.Owner.Login, r.Name, r.Owner.Login+"/"+r.Name, r.web(), r.Default, r.Language, r.Private, r.Archived, r.Fork, r.Permissions.Push)
		if e != nil {
			return 0, nil, e
		}
		count++
	}
	_, e = tx.Exec(ctx, `UPDATE github_connections SET last_synced_at=now(),updated_at=now() WHERE id=$1::text::uuid`, v.ID)
	return 200, gin.H{"synced": count, "page_limit": 100, "may_be_truncated": len(rs) == 100}, e
}
func (a *API) listRepos(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	var b []byte
	e := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(x ORDER BY x->>'full_name'),'[]'::jsonb) FROM (SELECT jsonb_build_object('id',r.id,'full_name',r.full_name,'url',r.repository_url,'default_branch',r.default_branch,'language',r.primary_language,'private',r.is_private,'archived',r.is_archived,'can_push',r.can_push) x FROM github_repositories r JOIN github_connections g ON g.id=r.connection_id AND g.user_id=r.user_id WHERE r.user_id=$1::text::uuid AND r.is_active AND g.status='active' LIMIT 100) z`, user).Scan(&b)
	return 200, gin.H{"repositories": json.RawMessage(b)}, e
}
func (a *API) storedRepo(ctx context.Context, tx pgx.Tx, user, id string) (connection, repository, error) {
	var r repository
	if !uuidRE.MatchString(id) {
		return connection{}, r, errInvalid
	}
	v, e := a.conn(ctx, tx, user)
	if e != nil {
		return v, r, e
	}
	e = tx.QueryRow(ctx, `SELECT github_repository_id,owner_login,repository_name,default_branch FROM github_repositories WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND connection_id=$3::text::uuid AND is_active`, id, user, v.ID).Scan(&r.ID, &r.Owner.Login, &r.Name, &r.Default)
	return v, r, e
}
func (a *API) importFile(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	q, e := url.ParseQuery(c.Request.URL.RawQuery)
	if e != nil || len(q) != 1 || len(q["path"]) != 1 || !validPath(q.Get("path")) {
		return 0, nil, errInvalid
	}
	v, r, e := a.storedRepo(ctx, tx, user, c.Param("id"))
	if e != nil {
		return 0, nil, e
	}
	r, e = a.gh.repo(ctx, v.Token, r)
	if e != nil {
		return 0, nil, e
	}
	head, e := a.gh.head(ctx, v.Token, r)
	if e != nil {
		return 0, nil, e
	}
	f, s, e := a.gh.file(ctx, v.Token, r, q.Get("path"), head)
	return 200, gin.H{"path": f.Path, "source_code": s, "blob_sha": f.SHA, "commit_sha": head, "repository": r.Owner.Login + "/" + r.Name, "sent_to_ai": false}, e
}
func (a *API) syncActivity(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	id := c.Param("id")
	v, r, e := a.storedRepo(ctx, tx, user, id)
	if e != nil {
		return 0, nil, e
	}
	r, e = a.gh.repo(ctx, v.Token, r)
	if e != nil {
		return 0, nil, e
	}
	var commits []struct {
		SHA    string   `json:"sha"`
		Author identity `json:"author"`
		Commit struct {
			Message string `json:"message"`
			Author  struct {
				Date time.Time `json:"date"`
			} `json:"author"`
		} `json:"commit"`
	}
	e = a.gh.call(ctx, v.Token, "GET", r.endpoint()+"/commits?per_page=30&author="+url.QueryEscape(v.Login)+"&sha="+url.QueryEscape(r.Default), nil, &commits)
	if e != nil {
		return 0, nil, e
	}
	var prs []struct {
		Number  int       `json:"number"`
		User    identity  `json:"user"`
		Title   string    `json:"title"`
		Created time.Time `json:"created_at"`
	}
	e = a.gh.call(ctx, v.Token, "GET", r.endpoint()+"/pulls?state=all&per_page=30&sort=created&direction=desc", nil, &prs)
	if e != nil {
		return 0, nil, e
	}
	if len(commits) > 30 || len(prs) > 30 {
		return 0, nil, errRemote
	}
	n, m := 0, 0
	for _, x := range commits {
		if x.Author.ID != v.GitHubID || !shaRE.MatchString(x.SHA) || x.Commit.Author.Date.IsZero() {
			continue
		}
		_, e = tx.Exec(ctx, `INSERT INTO github_activity(connection_id,user_id,repository_id,external_key,activity_type,title,activity_url,commit_sha,occurred_at) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,$4,'commit',$5,$6,$7,$8) ON CONFLICT(connection_id,external_key) DO UPDATE SET synced_at=now()`, v.ID, user, id, fmt.Sprintf("%d:commit:%s", r.ID, x.SHA), safeTitle(x.Commit.Message), r.web()+"/commit/"+x.SHA, x.SHA, x.Commit.Author.Date)
		if e != nil {
			return 0, nil, e
		}
		n++
	}
	for _, x := range prs {
		if x.User.ID != v.GitHubID || x.Number <= 0 || x.Created.IsZero() {
			continue
		}
		_, e = tx.Exec(ctx, `INSERT INTO github_activity(connection_id,user_id,repository_id,external_key,activity_type,title,activity_url,pull_request_number,occurred_at) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,$4,'pull_request',$5,$6,$7,$8) ON CONFLICT(connection_id,external_key) DO UPDATE SET synced_at=now()`, v.ID, user, id, fmt.Sprintf("%d:pr:%d", r.ID, x.Number), safeTitle(x.Title), fmt.Sprintf("%s/pull/%d", r.web(), x.Number), x.Number, x.Created)
		if e != nil {
			return 0, nil, e
		}
		m++
	}
	return 200, gin.H{"commits_observed": n, "pull_requests_observed": m, "scope": "first 30 default-branch authored commits and first 30 repository PRs; filtered to connected account"}, nil
}
func safeTitle(s string) string {
	r := []rune(strings.ReplaceAll(s, "\x00", ""))
	if len(r) > 300 {
		r = r[:300]
	}
	return string(r)
}
func (a *API) activity(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	var b []byte
	e := tx.QueryRow(ctx, `SELECT jsonb_build_object('scope','synced observations, not complete contribution history','commits',(SELECT count(*) FROM github_activity WHERE user_id=$1::text::uuid AND activity_type='commit' AND occurred_at>=now()-interval '90 days'),'pull_requests',(SELECT count(*) FROM github_activity WHERE user_id=$1::text::uuid AND activity_type='pull_request' AND occurred_at>=now()-interval '90 days'),'recent',COALESCE(jsonb_agg(x ORDER BY x->>'occurred_at' DESC),'[]'::jsonb)) FROM (SELECT jsonb_build_object('type',a.activity_type,'title',a.title,'url',a.activity_url,'occurred_at',a.occurred_at,'repository',r.full_name) x FROM github_activity a JOIN github_repositories r ON r.id=a.repository_id AND r.user_id=a.user_id WHERE a.user_id=$1::text::uuid AND a.occurred_at>=now()-interval '90 days' ORDER BY a.occurred_at DESC LIMIT 100) z`, user).Scan(&b)
	return 200, json.RawMessage(b), e
}

type previewRequest struct {
	RepositoryID   string `json:"repository_id"`
	Kind           string `json:"kind"`
	SourceID       string `json:"source_id"`
	Path           string `json:"path"`
	IdempotencyKey string `json:"idempotency_key"`
}
type publishMeta struct {
	BaseSHA  string         `json:"base_sha"`
	Digest   string         `json:"approval_digest"`
	Language string         `json:"language"`
	Result   *publishResult `json:"result,omitempty"`
}

const jobProjection = `jsonb_build_object('id',j.id,'repository_id',j.repository_id,'repository',r.full_name,'kind',j.publish_type,'status',j.status,'target_branch',j.target_branch,'target_path',j.target_path,'commit_message',j.commit_message,'content',j.content,'metadata',j.publish_metadata,'result_url',j.result_url,'result_commit_sha',j.result_commit_sha,'error',j.error_message,'created_at',j.created_at)`

func job(ctx context.Context, tx pgx.Tx, user, id string) ([]byte, error) {
	var b []byte
	if !uuidRE.MatchString(id) {
		return nil, errInvalid
	}
	e := tx.QueryRow(ctx, `SELECT `+jobProjection+` FROM github_publish_jobs j JOIN github_repositories r ON r.id=j.repository_id AND r.user_id=j.user_id WHERE j.user_id=$1::text::uuid AND j.id=$2::text::uuid AND j.publish_metadata?'approval_digest'`, user, id).Scan(&b)
	return b, e
}
func (a *API) getJob(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	b, e := job(ctx, tx, user, c.Param("id"))
	return 200, json.RawMessage(b), e
}
func (a *API) listJobs(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	var b []byte
	e := tx.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(x ORDER BY x->>'created_at' DESC),'[]'::jsonb) FROM (SELECT (`+jobProjection+`)-'content' AS x FROM github_publish_jobs j JOIN github_repositories r ON r.id=j.repository_id AND r.user_id=j.user_id WHERE j.user_id=$1::text::uuid AND j.publish_metadata?'approval_digest' ORDER BY j.created_at DESC LIMIT 50) z`, user).Scan(&b)
	return 200, gin.H{"jobs": json.RawMessage(b)}, e
}
func (a *API) preview(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	var r previewRequest
	if decode(c, &r) != nil || !uuidRE.MatchString(r.RepositoryID) || !uuidRE.MatchString(r.SourceID) || !uuidRE.MatchString(r.IdempotencyKey) || !validPath(r.Path) || (r.Kind != "solution" && r.Kind != "review_fix") {
		return 0, nil, errInvalid
	}
	var existing, repoID, sourceID, kind, p string
	e := tx.QueryRow(ctx, `SELECT id::text,repository_id::text,COALESCE(submission_id,review_id)::text,publish_type,target_path FROM github_publish_jobs WHERE user_id=$1::text::uuid AND idempotency_key=$2::text::uuid`, user, r.IdempotencyKey).Scan(&existing, &repoID, &sourceID, &kind, &p)
	if e == nil {
		if repoID != r.RepositoryID || sourceID != r.SourceID || kind != r.Kind || p != r.Path {
			return 0, nil, errConflict
		}
		b, e := job(ctx, tx, user, existing)
		return 200, json.RawMessage(b), e
	}
	if !errors.Is(e, pgx.ErrNoRows) {
		return 0, nil, e
	}
	var count int
	e = tx.QueryRow(ctx, `SELECT count(*) FROM github_publish_jobs WHERE user_id=$1::text::uuid AND created_at>now()-interval '24 hours'`, user).Scan(&count)
	if e != nil {
		return 0, nil, e
	}
	if count >= 5 {
		return 0, nil, errRate
	}
	var content, lang string
	var submission, review any
	if r.Kind == "solution" {
		submission = r.SourceID
		e = tx.QueryRow(ctx, `SELECT b.source_code,l.slug FROM submissions b JOIN practice_sessions s ON s.id=b.session_id AND s.user_id=b.user_id AND s.f8_managed JOIN questions q ON q.id=b.question_id AND q.requested_by=b.user_id JOIN programming_languages l ON l.id=q.language_id WHERE b.id=$1::text::uuid AND b.user_id=$2::text::uuid AND b.status='completed' AND b.verdict='accepted'`, r.SourceID, user).Scan(&content, &lang)
	} else {
		review = r.SourceID
		e = tx.QueryRow(ctx, `SELECT s.suggested_code,l.slug FROM code_reviews r JOIN review_suggestions s ON s.review_id=r.id JOIN programming_languages l ON l.id=r.language_id WHERE r.id=$1::text::uuid AND r.user_id=$2::text::uuid AND r.status='completed' AND s.verification_status='passed' AND s.tests_total>0 AND s.tests_passed=s.tests_total ORDER BY s.created_at,s.id LIMIT 1`, r.SourceID, user).Scan(&content, &lang)
	}
	if e != nil {
		return 0, nil, e
	}
	if !publishPath(r.Path, lang) || len(content) > 65536 || strings.TrimSpace(content) == "" || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return 0, nil, errInvalid
	}
	v, remote, e := a.storedRepo(ctx, tx, user, r.RepositoryID)
	if e != nil {
		return 0, nil, e
	}
	remote, e = a.gh.repo(ctx, v.Token, remote)
	if e != nil {
		return 0, nil, e
	}
	if remote.Archived || !remote.Permissions.Push {
		return 0, nil, errConflict
	}
	head, e := a.gh.head(ctx, v.Token, remote)
	if e != nil {
		return 0, nil, e
	}
	_, _, e = a.gh.file(ctx, v.Token, remote, r.Path, head)
	if !errors.Is(e, errMissing) {
		if e != nil {
			return 0, nil, e
		}
		return 0, nil, errConflict
	}
	msg := "Add CodeMentor " + strings.ReplaceAll(r.Kind, "_", " ")
	meta := publishMeta{BaseSHA: head, Digest: digest(user, r.RepositoryID, r.Kind, r.SourceID, r.Path, remote.Default, head, msg, content), Language: lang}
	b, _ := json.Marshal(meta)
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO github_publish_jobs(user_id,connection_id,repository_id,submission_id,review_id,publish_type,target_branch,target_path,commit_message,content,idempotency_key,publish_metadata) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,$4::text::uuid,$5::text::uuid,$6,$7,$8,$9,$10,$11::text::uuid,$12::jsonb) RETURNING id::text`, user, v.ID, r.RepositoryID, submission, review, r.Kind, remote.Default, r.Path, msg, content, r.IdempotencyKey, string(b)).Scan(&id)
	if e != nil {
		return 0, nil, e
	}
	b, e = job(ctx, tx, user, id)
	return 201, json.RawMessage(b), e
}
func (a *API) cancel(ctx context.Context, tx pgx.Tx, user string, c *gin.Context) (int, any, error) {
	id := c.Param("id")
	if !uuidRE.MatchString(id) {
		return 0, nil, errInvalid
	}
	tag, e := tx.Exec(ctx, `UPDATE github_publish_jobs SET status='cancelled',completed_at=now(),updated_at=now() WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='pending_approval' AND publish_metadata?'approval_digest'`, id, user)
	if e != nil {
		return 0, nil, e
	}
	if tag.RowsAffected() != 1 {
		return 0, nil, errConflict
	}
	return 200, gin.H{"status": "cancelled"}, nil
}
func (a *API) approve(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		c.JSON(401, gin.H{"error": "authentication required"})
		return
	}
	if a.vault == nil {
		fail(c, errDisabled)
		return
	}
	var input struct {
		Approve bool   `json:"approve"`
		Digest  string `json:"approval_digest"`
	}
	id := c.Param("id")
	if decode(c, &input) != nil || !input.Approve || len(input.Digest) != 64 || !uuidRE.MatchString(id) {
		fail(c, errInvalid)
		return
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		fail(c, errRate)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 75*time.Second)
	defer cancel()
	tx, e := a.begin(ctx, u.ID, false)
	if e != nil {
		fail(c, e)
		return
	}
	defer tx.Rollback(context.Background())
	var repoID, sourceID, kind, p, baseBranch, content, msg, state string
	var raw []byte
	e = tx.QueryRow(ctx, `SELECT repository_id::text,COALESCE(submission_id,review_id)::text,publish_type,target_path,target_branch,content,commit_message,status,publish_metadata FROM github_publish_jobs WHERE user_id=$1::text::uuid AND id=$2::text::uuid AND publish_metadata?'approval_digest' FOR UPDATE`, u.ID, id).Scan(&repoID, &sourceID, &kind, &p, &baseBranch, &content, &msg, &state, &raw)
	if e != nil {
		fail(c, e)
		return
	}
	var meta publishMeta
	if json.Unmarshal(raw, &meta) != nil || state != "pending_approval" || input.Digest != meta.Digest || meta.Digest != digest(u.ID, repoID, kind, sourceID, p, baseBranch, meta.BaseSHA, msg, content) || !publishPath(p, meta.Language) {
		fail(c, errConflict)
		return
	}
	if e = busy(ctx, tx, u.ID); e != nil {
		fail(c, e)
		return
	}
	v, r, e := a.storedRepo(ctx, tx, u.ID, repoID)
	if e != nil {
		fail(c, e)
		return
	}
	tag, e := tx.Exec(ctx, `UPDATE github_publish_jobs SET status='running',approved_at=now(),updated_at=now() WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='pending_approval'`, id, u.ID)
	if e != nil || tag.RowsAffected() != 1 {
		fail(c, errConflict)
		return
	}
	if e = tx.Commit(ctx); e != nil {
		fail(c, e)
		return
	} // Durable claim before any remote write. No automatic retry, including on lost responses.
	result, remoteErr := a.gh.publish(ctx, v.Token, r, id, meta.BaseSHA, baseBranch, p, content, msg)
	meta.Result = &result
	raw, _ = json.Marshal(meta)
	saveCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if remoteErr != nil {
		_, e = a.pool.Exec(saveCtx, `UPDATE github_publish_jobs SET status='failed',error_message=$3,completed_at=now(),updated_at=now(),publish_metadata=$4::jsonb WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='running'`, id, u.ID, "publish stopped at "+result.Stage+"; inspect GitHub before creating a new job", string(raw))
		if e != nil {
			fail(c, e)
			return
		}
		c.JSON(502, gin.H{"error": "publish incomplete; inspect remote branch and PR before retrying", "id": id, "stage": result.Stage})
		return
	}
	_, e = a.pool.Exec(saveCtx, `UPDATE github_publish_jobs SET status='succeeded',result_commit_sha=$3,result_url=$4,completed_at=now(),updated_at=now(),publish_metadata=$5::jsonb WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='running'`, id, u.ID, result.Commit, result.URL, string(raw))
	if e != nil {
		fail(c, e)
		return
	}
	c.JSON(200, gin.H{"id": id, "status": "succeeded", "result": result})
}
