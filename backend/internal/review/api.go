package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
)

type Intelligence interface {
	Retrieve(context.Context, ai.RAGQuery) ([]ai.RAGHit, error)
	Generate(context.Context, ai.GenerationRequest) (ai.GenerationResponse, error)
}
type API struct {
	pool        *pgxpool.Pool
	llm         Intelligence
	runner      Runner
	cloudRunner Runner
	slots       chan struct{}
}

func NewAPI(pool *pgxpool.Pool, llm *ai.LLMClient, runner Runner) *API {
	a := &API{pool: pool, runner: runner, slots: make(chan struct{}, 1)}
	if llm != nil {
		a.llm = llm
	}
	return a
}

// EnableCloudVerification is for user-supplied review cases only, never grading.
func (a *API) EnableCloudVerification(runner Runner) { a.cloudRunner = runner }

func (a *API) verifyCorrection(ctx context.Context, r Request, corrected string) Verification {
	if !r.Verify || corrected == "" || a.runner != nil || a.cloudRunner == nil {
		return Verify(ctx, a.runner, r, corrected)
	}
	if !r.CloudConsent {
		return Verification{Status: "unavailable", Reason: "external_execution_consent_required"}
	}
	v := Verify(ctx, a.cloudRunner, r, corrected)
	v.Executor = "onlinecompiler"
	return v
}

func (a *API) RegisterRoutes(router *gin.Engine, tokens *auth.TokenManager) {
	g := router.Group("/api/v1/reviews", auth.RequireAuth(a.pool, tokens))
	g.POST("", a.create)
	g.GET("", a.blockStrictRead, a.list)
	g.GET("/:id", a.blockStrictRead, a.get)
}

// During strict practice, past AI corrections are also unavailable through review APIs.
func (a *API) blockStrictRead(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		c.AbortWithStatusJSON(401, gin.H{"error": "authentication required"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	var active bool
	if e := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND expires_at>clock_timestamp())`, u.ID).Scan(&active); e != nil {
		c.AbortWithStatusJSON(503, gin.H{"error": "practice state unavailable"})
		return
	}
	if active {
		c.AbortWithStatusJSON(409, gin.H{"error": "AI review history disabled during strict practice"})
		return
	}
	c.Next()
}
func fail(c *gin.Context, code int, msg string) { c.JSON(code, gin.H{"error": msg}) }

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var errBudget = errors.New("review daily budget exceeded")
var errStrictReview = errors.New("strict practice active")

func (a *API) reserve(ctx context.Context, user string, r Request) (string, error) {
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	// Transaction-level user lock protects the rolling 24-hour review budget across instances.
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201885,hashtext($1))`, user); e != nil {
		return "", e
	}
	var strict bool
	if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND expires_at>clock_timestamp())`, user).Scan(&strict); e != nil {
		return "", e
	}
	if strict {
		return "", errStrictReview
	}
	var count int
	if e = tx.QueryRow(ctx, `SELECT count(*) FROM code_reviews WHERE user_id=$1::text::uuid AND created_at>now()-interval '24 hours'`, user).Scan(&count); e != nil {
		return "", e
	}
	if count >= 5 {
		return "", errBudget
	}
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO code_reviews(user_id,language_id,source_code,status) SELECT $1::text::uuid,id,$2,'running' FROM programming_languages WHERE slug=$3 AND is_active RETURNING id::text`, user, r.Source, r.Language).Scan(&id)
	if e != nil {
		return "", e
	}
	if e = tx.Commit(ctx); e != nil {
		return "", e
	}
	return id, nil
}
func retrievalQuery(r Request, signals []Static) string {
	parts := []string{}
	for _, s := range signals {
		parts = append(parts, s.Message)
	}
	// ASCII-bounded query keeps the BGE token budget safe even for dense code.
	// Full original source is retained for AI review; this is only local retrieval.
	q := strings.Map(func(ch rune) rune {
		if ch < 32 || ch > 126 {
			return ' '
		}
		return ch
	}, r.Language+" "+strings.Join(parts, " ")+" "+r.Source)
	if len(q) > 400 {
		q = q[:400]
	}
	return q
}
func (a *API) markFailed(id, user, reason string, signals []Static, start time.Time, requestID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	data, _ := json.Marshal(map[string]any{"static_signals": signals, "failure": reason})
	_, e := a.pool.Exec(ctx, `UPDATE code_reviews SET status='failed',completed_at=now(),error_message=$3,latency_ms=$4,review_metadata=$5::jsonb,llm_request_id=NULLIF($6,'')::uuid WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='running'`, id, user, reason, time.Since(start).Milliseconds(), string(data), requestID)
	if e != nil {
		log.Print("review failure persistence unavailable")
	}
}
func (a *API) create(c *gin.Context) {
	if a.llm == nil {
		fail(c, 503, "review service unavailable")
		return
	}
	if c.ContentType() != "application/json" {
		fail(c, 415, "application/json required")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 65536)
	raw, e := io.ReadAll(c.Request.Body)
	if e != nil {
		fail(c, 413, "request too large")
		return
	}
	var r Request
	if decodeStrict(string(raw), &r) != nil || r.Validate() != nil {
		fail(c, 400, "invalid review request; external AI consent required")
		return
	}
	user, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	select {
	case a.slots <- struct{}{}:
		defer func() { <-a.slots }()
	default:
		c.Header("Retry-After", "5")
		fail(c, 429, "review service busy")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Minute)
	defer cancel()
	start := time.Now()
	var strict bool
	if e := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>now()))`, user.ID).Scan(&strict); e != nil {
		fail(c, 503, "practice state unavailable")
		return
	}
	if strict {
		fail(c, 409, "AI review disabled during strict practice")
		return
	}
	id, e := a.reserve(ctx, user.ID, r)
	if errors.Is(e, errStrictReview) {
		fail(c, 409, "AI review disabled during strict practice")
		return
	}
	if errors.Is(e, errBudget) {
		fail(c, 429, "review daily budget exhausted")
		return
	}
	if e != nil {
		fail(c, 503, "review storage unavailable")
		return
	}
	signals := StaticAnalyze(r.Language, r.Source)
	requestID := ""
	finishError := func(status int, reason string) {
		a.markFailed(id, user.ID, reason, signals, start, requestID)
		c.JSON(status, gin.H{"error": reason, "review_id": id})
	}
	hits, e := a.llm.Retrieve(ctx, ai.RAGQuery{Query: retrievalQuery(r, signals), Language: r.Language, K: 3})
	if e != nil {
		finishError(503, "retrieval_unavailable")
		return
	}
	gen, e := BuildGeneration(r, signals, hits, user.ID)
	if e != nil {
		finishError(400, "context_budget_exceeded")
		return
	}
	result, e := a.llm.Generate(ctx, gen)
	if e != nil {
		if errors.Is(e, ai.ErrLLMBusy) {
			finishError(429, "llm_budget_or_capacity")
		} else {
			finishError(503, "llm_unavailable")
		}
		return
	}
	if !uuidRE.MatchString(result.RequestID) || result.Structured == nil {
		finishError(502, "invalid_model_response")
		return
	}
	requestID = result.RequestID
	analysis, e := Parse(result.Structured.Answer, r.Source, len(hits))
	if e != nil {
		finishError(502, "invalid_review_output")
		return
	}
	v := Verification{Status: "unverified", Reason: "not_requested"}
	if r.Verify {
		// Recheck immediately before invoking any executor.
		if e := a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>now()))`, user.ID).Scan(&strict); e != nil || strict {
			v = Verification{Status: "unavailable", Reason: "practice_state_changed"}
		} else {
			v = a.verifyCorrection(ctx, r, analysis.Corrected)
		}
	}
	if e = a.persist(ctx, id, user.ID, r, signals, hits, result, analysis, v, time.Since(start)); e != nil {
		finishError(503, "review_persistence_failed")
		return
	}
	body, e := a.read(ctx, user.ID, id)
	if e != nil {
		c.JSON(201, gin.H{"id": id, "status": "completed"})
		return
	}
	c.Data(201, "application/json", body)
}
func known(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}
func (a *API) persist(ctx context.Context, id, user string, r Request, signals []Static, hits []ai.RAGHit, gen ai.GenerationResponse, an Analysis, v Verification, elapsed time.Duration) error {
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	meta, e := json.Marshal(map[string]any{"static_signals": signals, "retrieved_chunks": len(hits), "complexity_and_score": "ai_estimate_not_benchmark", "citation_validation": "identity_only_not_semantic_entailment", "usage": gen.Usage, "known_total_tokens": gen.KnownTotalTokens, "usage_complete": gen.UsageComplete, "prompt_version": gen.PromptVersion, "verification": v, "explanation_language": r.ExplanationLanguage})
	if e != nil {
		return e
	}
	for _, f := range an.Findings {
		var findingID string
		e = tx.QueryRow(ctx, `INSERT INTO review_findings(review_id,category,severity,title,description,recommendation,start_line,end_line) VALUES($1::text::uuid,$2,$3,$4,$5,$6,$7,$8) RETURNING id::text`, id, f.Category, f.Severity, f.Title, f.Description, f.Recommendation, f.Start, f.End).Scan(&findingID)
		if e != nil {
			return e
		}
		for _, n := range f.Evidence {
			h := hits[n-1]
			tag, e := tx.Exec(ctx, `INSERT INTO review_citations(review_id,finding_id,chunk_id,similarity_score,retrieval_rank,quoted_excerpt) SELECT $1::text::uuid,$2::text::uuid,k.id,$4,$5,k.content FROM knowledge_chunks k JOIN knowledge_documents d ON d.id=k.document_id JOIN knowledge_sources s ON s.id=d.source_id JOIN programming_languages l ON l.id=s.language_id WHERE k.id=$3::text::uuid AND k.content=$6 AND l.slug=$7 AND s.ingestion_allowed`, id, findingID, h.ChunkID, h.Similarity, h.Rank, h.Content, r.Language)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return fmt.Errorf("citation identity mismatch")
			}
		}
	}
	if an.Corrected != "" {
		details, e := json.Marshal(v)
		if e != nil {
			return e
		}
		_, e = tx.Exec(ctx, `INSERT INTO review_suggestions(review_id,title,explanation,suggested_code,verification_status,tests_total,tests_passed,verification_details,verified_at) VALUES($1::text::uuid,'Suggested corrected code',$2,$3,$4,$5,$6,$7::jsonb,CASE WHEN $4::varchar IN ('passed','failed') THEN now() ELSE NULL END)`, id, an.FixExplanation, an.Corrected, v.Status, v.Total, v.Passed, string(details))
		if e != nil {
			return e
		}
	}
	tag, e := tx.Exec(ctx, `UPDATE code_reviews SET status='completed',summary=$3,quality_score=$4,time_complexity=$5,space_complexity=$6,ai_provider=$7,ai_model=$8,input_tokens=$9,output_tokens=$10,latency_ms=$11,completed_at=now(),llm_request_id=$12::text::uuid,review_metadata=$13::jsonb WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='running'`, id, user, an.Summary, an.Quality, an.Time, an.Space, gen.Provider, gen.Model, known(gen.Usage.InputTokens), known(gen.Usage.OutputTokens), elapsed.Milliseconds(), gen.RequestID, string(meta))
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("review state mismatch")
	}
	return tx.Commit(ctx)
}
func (a *API) read(ctx context.Context, user, id string) ([]byte, error) {
	var body []byte
	e := a.pool.QueryRow(ctx, `SELECT (to_jsonb(r)-'user_id') || jsonb_build_object('language',l.slug,'findings',COALESCE((SELECT jsonb_agg(to_jsonb(f) ORDER BY f.created_at,f.id) FROM review_findings f WHERE f.review_id=r.id),'[]'::jsonb),'suggestions',COALESCE((SELECT jsonb_agg(to_jsonb(s) ORDER BY s.created_at,s.id) FROM review_suggestions s WHERE s.review_id=r.id),'[]'::jsonb),'citations',COALESCE((SELECT jsonb_agg(to_jsonb(c) || jsonb_build_object('title',d.title,'document_url',d.document_url,'heading',k.heading) ORDER BY c.retrieval_rank,c.id) FROM review_citations c JOIN knowledge_chunks k ON k.id=c.chunk_id JOIN knowledge_documents d ON d.id=k.document_id WHERE c.review_id=r.id),'[]'::jsonb)) FROM code_reviews r JOIN programming_languages l ON l.id=r.language_id WHERE r.id=$1::text::uuid AND r.user_id=$2::text::uuid`, id, user).Scan(&body)
	return body, e
}
func (a *API) get(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	id := c.Param("id")
	if !uuidRE.MatchString(id) {
		fail(c, 400, "invalid review id")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	body, e := a.read(ctx, u.ID, id)
	if errors.Is(e, pgx.ErrNoRows) {
		fail(c, 404, "review not found")
		return
	}
	if e != nil {
		fail(c, 503, "review storage unavailable")
		return
	}
	c.Data(200, "application/json", body)
}
func (a *API) list(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	limit, e := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if e != nil || limit < 1 || limit > 50 {
		fail(c, 400, "invalid limit")
		return
	}
	offset, e := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if e != nil || offset < 0 || offset > 10000 {
		fail(c, 400, "invalid offset")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	var body []byte
	e = a.pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(q) ORDER BY q.created_at DESC,q.id DESC),'[]'::jsonb) FROM (SELECT r.id,r.status,r.summary,r.quality_score,r.created_at,r.completed_at,l.slug AS language FROM code_reviews r JOIN programming_languages l ON l.id=r.language_id WHERE r.user_id=$1::text::uuid ORDER BY r.created_at DESC,r.id DESC LIMIT $2 OFFSET $3) q`, u.ID, limit, offset).Scan(&body)
	if e != nil {
		fail(c, 503, "review storage unavailable")
		return
	}
	c.JSON(200, gin.H{"reviews": json.RawMessage(body), "limit": limit, "offset": offset})
}
