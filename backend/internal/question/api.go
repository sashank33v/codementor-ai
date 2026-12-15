package question

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	"github.com/sashank33v/codementor-ai/backend/internal/execution"
)

type Intelligence interface {
	Retrieve(context.Context, ai.RAGQuery) ([]ai.RAGHit, error)
	Generate(context.Context, ai.GenerationRequest) (ai.GenerationResponse, error)
}
type API struct {
	pool          *pgxpool.Pool
	llm           Intelligence
	runner        execution.Runner
	cloudPractice bool
	slot          chan struct{}
}

func NewAPI(pool *pgxpool.Pool, llm *ai.LLMClient, runner execution.Runner) *API {
	a := &API{pool: pool, runner: runner, slot: make(chan struct{}, 1)}
	if llm != nil {
		a.llm = llm
	}
	return a
}

// Cloud reference validation is opt-in, using only synthetic server-generated inputs.
func (a *API) EnableCloudPractice(runner *execution.CloudPracticeRunner) {
	if a.runner == nil && runner != nil {
		a.runner = runner
		a.cloudPractice = true
	}
}
func (a *API) executionScope() string {
	if a.cloudPractice {
		return execution.CloudLearningScope
	}
	return execution.PrivateScope
}
func (a *API) executionConsentAllowed(r Request) bool { return !a.cloudPractice || r.CloudConsent }
func (a *API) RegisterRoutes(router *gin.Engine, tokens *auth.TokenManager) {
	g := router.Group("/api/v1/questions", auth.RequireAuth(a.pool, tokens))
	g.GET("/topics", a.topics)
	g.POST("/generate", a.generate)
	g.GET("", a.list)
	g.GET("/:id", a.get)
}
func (a *API) topics(c *gin.Context) {
	c.JSON(200, gin.H{"topics": Topics, "languages": []string{"go", "python", "javascript"}, "generation_available": a.llm != nil && a.runner != nil, "cloud_practice": a.cloudPractice, "validation_scope": "bounded_array_contracts"})
}
func fail(c *gin.Context, status int, msg string) { c.JSON(status, gin.H{"error": msg}) }

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var errStrict = errors.New("strict practice active")
var errBudget = errors.New("generation budget exhausted")
var errBusy = errors.New("generation already running")
var errExhausted = errors.New("all contract variants already generated")

func strict(ctx context.Context, tx pgx.Tx, user string) (bool, error) {
	var v bool
	e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>now()))`, user).Scan(&v)
	return v, e
}
func (a *API) reserve(ctx context.Context, user string, r Request, t Topic) (string, Contract, error) {
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return "", Contract{}, e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201886,hashtext($1))`, user); e != nil {
		return "", Contract{}, e
	}
	v, e := strict(ctx, tx, user)
	if e != nil {
		return "", Contract{}, e
	}
	if v {
		return "", Contract{}, errStrict
	}
	if _, e = tx.Exec(ctx, `UPDATE question_generation_attempts SET status='failed',error_code='stale_attempt',finished_at=now() WHERE user_id=$1::text::uuid AND status='started' AND created_at<now()-interval '10 minutes'`, user); e != nil {
		return "", Contract{}, e
	}
	var active bool
	var count int
	if e = tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE created_at>now()-interval '24 hours'),COALESCE(bool_or(status='started'),false) FROM question_generation_attempts WHERE user_id=$1::text::uuid`, user).Scan(&count, &active); e != nil {
		return "", Contract{}, e
	}
	if active {
		return "", Contract{}, errBusy
	}
	if count >= 5 {
		return "", Contract{}, errBudget
	}
	var langID int
	if e = tx.QueryRow(ctx, `SELECT id FROM programming_languages WHERE slug=$1 AND is_active`, r.Language).Scan(&langID); e != nil {
		return "", Contract{}, e
	}
	n := t.Max - t.Min + 1
	start, e := random(n)
	if e != nil {
		return "", Contract{}, e
	}
	var contract Contract
	found := false
	for i := 0; i < n; i++ {
		candidate := NewContract(t, t.Min+(start+i)%n)
		var used bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM questions WHERE requested_by=$1::text::uuid AND language_id=$2 AND fingerprint=$3)`, user, langID, candidate.Fingerprint()).Scan(&used); e != nil {
			return "", Contract{}, e
		}
		if !used {
			contract = candidate
			found = true
			break
		}
	}
	if !found {
		return "", Contract{}, errExhausted
	}
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO question_generation_attempts(user_id,language_id,topic,difficulty,contract_parameter) VALUES($1::text::uuid,$2,$3,$4,$5) RETURNING id::text`, user, langID, r.Topic, r.Difficulty, contract.Parameter).Scan(&id)
	if e != nil {
		return "", Contract{}, e
	}
	if e = tx.Commit(ctx); e != nil {
		return "", Contract{}, e
	}
	return id, contract, nil
}
func (a *API) markFailed(id, user, reason, requestID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, e := a.pool.Exec(ctx, `UPDATE question_generation_attempts SET status='failed',error_code=$3,finished_at=now(),llm_request_id=NULLIF($4::text,'')::uuid WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='started'`, id, user, reason, requestID); e != nil {
		log.Print("question generation failure persistence unavailable")
	}
}
func (a *API) generate(c *gin.Context) {
	if c.ContentType() != "application/json" {
		fail(c, 415, "application/json required")
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	raw, e := io.ReadAll(c.Request.Body)
	if e != nil {
		fail(c, 413, "request too large")
		return
	}
	var r Request
	if decode(string(raw), &r) != nil {
		fail(c, 400, "invalid generation request")
		return
	}
	t, e := r.Validate()
	if e != nil {
		fail(c, 400, "unsupported topic/difficulty/language or missing external AI consent")
		return
	}
	if !a.executionConsentAllowed(r) {
		fail(c, 400, "external execution consent required for cloud learning")
		return
	}
	if a.llm == nil || a.runner == nil {
		fail(c, 503, "generation requires configured AI and an approved executor")
		return
	}
	user, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	select {
	case a.slot <- struct{}{}:
		defer func() { <-a.slot }()
	default:
		fail(c, 429, "generation service busy")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 7*time.Minute)
	defer cancel()
	id, contract, e := a.reserve(ctx, user.ID, r, t)
	if e != nil {
		switch {
		case errors.Is(e, errStrict):
			fail(c, 409, "AI generation disabled during strict practice")
		case errors.Is(e, errExhausted):
			fail(c, 409, "all supported variants already generated for this topic and language")
		case errors.Is(e, errBudget), errors.Is(e, errBusy):
			fail(c, 429, e.Error())
		default:
			fail(c, 503, "generation storage unavailable")
		}
		return
	}
	rid := ""
	stop := func(code int, reason string) { a.markFailed(id, user.ID, reason, rid); fail(c, code, reason) }
	readyCtx, readyCancel := context.WithTimeout(ctx, 5*time.Second)
	e = a.runner.Ready(readyCtx)
	readyCancel()
	if e != nil {
		stop(503, "execution_unavailable")
		return
	}
	hits, e := a.llm.Retrieve(ctx, ai.RAGQuery{Query: "Integer arrays loops " + contract.Description, Language: r.Language, K: 2})
	if e != nil {
		stop(503, "retrieval_unavailable")
		return
	}
	gen, e := BuildGeneration(r, contract, hits, user.ID)
	if e != nil {
		stop(400, "context_budget_exceeded")
		return
	}
	cases, e := ServerCases(contract)
	if e != nil {
		stop(503, "server_case_generation_failed")
		return
	}
	// Provider limits differ from the private sandbox. Keep a consistent 256 MiB
	// budget in saved cloud cases (Node startup can exceed the private 128 MiB).
	if a.cloudPractice {
		for i := range cases {
			cases[i].MemoryMB = 256
			cases[i].TimeoutMS = 3000
		}
	}
	var result ai.GenerationResponse
	var cand Candidate
	// One bounded repair attempt for model defects only. The exact same
	// server-owned cases are never sent to the LLM. In consented cloud learning,
	// synthetic inputs (not expected outputs) are sent to the execution provider.
	for attempt := 1; attempt <= 2; attempt++ {
		var active bool
		if e = a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>now()))`, user.ID).Scan(&active); e != nil || active {
			stop(409, "practice_state_changed")
			return
		}
		result, e = a.llm.Generate(ctx, gen)
		if e != nil {
			if errors.Is(e, ai.ErrLLMBusy) {
				stop(429, "llm_budget_or_capacity")
			} else {
				stop(503, "llm_unavailable")
			}
			return
		}
		if !uuidRE.MatchString(result.RequestID) || result.Structured == nil || result.PromptVersion != "f7-question-v2" {
			stop(502, "invalid_model_response")
			return
		}
		rid = result.RequestID
		// Log only bounded, server-controlled diagnostic labels; no model output or test data.
		reason := ""
		cand, e = ParseReference(result.Structured.Answer, contract)
		if e != nil {
			reason = "invalid_generated_question"
		} else {
			if e = a.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND mode='strict' AND status='active' AND (expires_at IS NULL OR expires_at>now()))`, user.ID).Scan(&active); e != nil || active {
				stop(409, "practice_state_changed")
				return
			}
			if e = ValidateReference(ctx, a.runner, r.Language, cand, cases); e != nil {
				if !errors.Is(e, ErrReference) {
					stop(503, "reference_validation_unavailable")
					return
				}
				reason = "reference_solution_failed"
			}
		}
		if reason == "" {
			break
		}
		log.Printf("question reference rejected language=%s topic=%s attempt=%d reason=%s request_id=%s", r.Language, r.Topic, attempt, reason, rid)
		if attempt == 2 {
			stop(502, reason)
			return
		}
		if ctx.Err() != nil {
			stop(503, "reference_validation_unavailable")
			return
		}
		gen.UserInput = "The prior candidate failed server validation. Write a fresh complete standalone reference program for the same exact contract. Check negative values, bounds, and input/output formatting. Return only code in the answer string."
	}
	qid, e := a.publish(ctx, id, user.ID, r, contract, cand, cases, result, hits)
	if e != nil {
		if errors.Is(e, errStrict) {
			stop(409, "practice_state_changed")
		} else {
			stop(503, "question_persistence_failed")
		}
		return
	}
	body, e := a.read(ctx, user.ID, qid)
	if e != nil {
		c.JSON(201, gin.H{"id": qid, "status": "validated"})
		return
	}
	c.Data(201, "application/json", body)
}
func (a *API) publish(ctx context.Context, attempt, user string, r Request, contract Contract, cand Candidate, cases []execution.TestCase, result ai.GenerationResponse, hits []ai.RAGHit) (string, error) {
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201886,hashtext($1))`, user); e != nil {
		return "", e
	}
	v, e := strict(ctx, tx, user)
	if e != nil {
		return "", e
	}
	if v {
		return "", errStrict
	}
	var lang int
	var parameter int
	var topic, diff string
	e = tx.QueryRow(ctx, `SELECT language_id,topic,difficulty,contract_parameter FROM question_generation_attempts WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='started' FOR UPDATE`, attempt, user).Scan(&lang, &topic, &diff, &parameter)
	if e != nil {
		return "", e
	}
	if topic != r.Topic || diff != r.Difficulty || parameter != contract.Parameter || len(cases) != 5 {
		return "", ErrInvalid
	}
	// Store provenance, not raw LLM output or hidden cases in metadata.
	ids := make([]string, 0, len(hits))
	for _, h := range hits {
		ids = append(ids, h.ChunkID)
	}
	meta, e := json.Marshal(map[string]any{"contract_version": "f7-contract-v1", "ai_candidate_title": cand.Title, "parameter": contract.Parameter, "tests_passed": 5, "oracle_generated_hidden": 3, "case_generation": "server_oracle_v2", "validation_scope": "finite_tests_not_proof", "execution_scope": a.executionScope(), "retrieved_chunk_ids": ids, "provider": result.Provider, "usage": result.Usage, "known_total_tokens": result.KnownTotalTokens, "usage_complete": result.UsageComplete, "prompt_version": result.PromptVersion})
	if e != nil {
		return "", e
	}
	var qid string
	// Only canonical title, statement and constraints are public. The AI candidate title stays private.
	e = tx.QueryRow(ctx, `INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,constraints,input_format,output_format,generation_model,fingerprint,status,llm_request_id,generation_metadata) VALUES($1::text::uuid,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'draft',$12::text::uuid,$13::jsonb) RETURNING id::text`, user, lang, contract.PublicTitle(), r.Topic, r.Difficulty, contract.Description, contract.Constraints, contract.Input, contract.Output, result.Model, contract.Fingerprint(), result.RequestID, string(meta)).Scan(&qid)
	if e != nil {
		return "", e
	}
	for _, tc := range cases {
		if _, e = tx.Exec(ctx, `INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb) VALUES($1::text::uuid,$2,$3,$4,$5,$6,$7)`, qid, tc.Number, tc.Input, tc.Expected, tc.Hidden, tc.TimeoutMS, tc.MemoryMB); e != nil {
			return "", e
		}
	}
	if _, e = tx.Exec(ctx, `INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at) VALUES($1::text::uuid,$2,true,now())`, qid, cand.Reference); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, `UPDATE questions SET status='validated',validated_at=now(),updated_at=now() WHERE id=$1::text::uuid`, qid); e != nil {
		return "", e
	}
	tag, e := tx.Exec(ctx, `UPDATE question_generation_attempts SET status='completed',finished_at=now(),question_id=$3::text::uuid,llm_request_id=$4::text::uuid WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='started'`, attempt, user, qid, result.RequestID)
	if e != nil {
		return "", e
	}
	if tag.RowsAffected() != 1 {
		return "", ErrInvalid
	}
	return qid, tx.Commit(ctx)
}

// Explicit allowlist, never serialize the full questions row, metadata, reference or hidden cases.
func (a *API) read(ctx context.Context, user, id string) ([]byte, error) {
	var data []byte
	e := a.pool.QueryRow(ctx, `SELECT jsonb_build_object('id',q.id,'title',q.title,'language',l.slug,'topic',q.topic,'difficulty',q.difficulty,'description',q.description,'constraints',q.constraints,'input_format',q.input_format,'output_format',q.output_format,'starter_code',q.starter_code,'status',q.status,'validated_at',q.validated_at,'execution_scope',COALESCE(q.generation_metadata->>'execution_scope','private'),'examples',COALESCE((SELECT jsonb_agg(jsonb_build_object('case_number',t.case_number,'stdin',t.input_data,'expected_stdout',t.expected_output) ORDER BY t.case_number) FROM question_test_cases t WHERE t.question_id=q.id AND NOT t.is_hidden),'[]'::jsonb),'hidden_case_count',(SELECT count(*) FROM question_test_cases t WHERE t.question_id=q.id AND t.is_hidden)) FROM questions q JOIN programming_languages l ON l.id=q.language_id WHERE q.id=$1::text::uuid AND q.requested_by=$2::text::uuid AND q.status='validated'`, id, user).Scan(&data)
	return data, e
}
func (a *API) get(c *gin.Context) {
	id := c.Param("id")
	if !uuidRE.MatchString(id) {
		fail(c, 400, "invalid question id")
		return
	}
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	data, e := a.read(ctx, u.ID, id)
	if errors.Is(e, pgx.ErrNoRows) {
		fail(c, 404, "question not found")
		return
	}
	if e != nil {
		fail(c, 503, "question storage unavailable")
		return
	}
	c.Data(200, "application/json", data)
}
func (a *API) list(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	var data []byte
	e := a.pool.QueryRow(ctx, `SELECT jsonb_build_object('questions',COALESCE(jsonb_agg(row_data ORDER BY created_at DESC,id DESC),'[]'::jsonb)) FROM (SELECT q.id,q.created_at,jsonb_build_object('id',q.id,'title',q.title,'language',l.slug,'topic',q.topic,'difficulty',q.difficulty,'status',q.status,'validated_at',q.validated_at) AS row_data FROM questions q JOIN programming_languages l ON l.id=q.language_id WHERE q.requested_by=$1::text::uuid AND q.status='validated' ORDER BY q.created_at DESC,q.id DESC LIMIT 50) s`, u.ID).Scan(&data)
	if e != nil {
		fail(c, 503, "question storage unavailable")
		return
	}
	c.Data(http.StatusOK, "application/json", data)
}
