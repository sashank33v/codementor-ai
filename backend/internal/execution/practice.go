package execution

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
)

// F8 shares F3's admission limiter, runner and output comparison rules.
func (a *API) registerPractice(router *gin.Engine, tokens *auth.TokenManager) {
	g := router.Group("/api/v1/practice/sessions", auth.RequireAuth(a.pool, tokens))
	g.POST("", a.startPractice)
	g.GET("", a.listPractice)
	g.GET("/:id", a.getPractice)
	g.POST("/:id/sample", a.samplePractice)
	g.POST("/:id/submit", a.finalPractice)
	g.POST("/:id/abandon", a.abandonPractice)
}

// Lazily expire managed sessions and recover abandoned grading requests. Scope all writes to the current owner.
func (a *API) refreshPractice(ctx context.Context, user string) error {
	_, e := a.pool.Exec(ctx, `UPDATE practice_sessions SET status='expired',completed_at=clock_timestamp() WHERE user_id=$1::text::uuid AND f8_managed AND status='active' AND expires_at<=clock_timestamp()`, user)
	if e != nil {
		return e
	}
	_, e = a.pool.Exec(ctx, `UPDATE submissions b SET status='failed',error_message='grading_interrupted',completed_at=clock_timestamp() FROM practice_sessions s WHERE b.session_id=s.id AND b.user_id=$1::text::uuid AND s.f8_managed AND b.status='running' AND b.submitted_at<clock_timestamp()-interval '5 minutes'`, user)
	return e
}

// Acquire the same owner locks as F6 and F7 before checking in-flight AI operations.
func (a *API) createPractice(ctx context.Context, user string, r practiceStart) (string, error) {
	if !r.valid() || !a.practiceModeAllowed(r.Mode) {
		return "", errPracticeInvalid
	}
	if e := a.refreshPractice(ctx, user); e != nil {
		return "", e
	}
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return "", e
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201885,hashtext($1))`, user); e != nil {
		return "", e
	}
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(741201886,hashtext($1))`, user); e != nil {
		return "", e
	}
	var busy bool
	e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM practice_sessions WHERE user_id=$1::text::uuid AND status='active' AND (expires_at IS NULL OR expires_at>clock_timestamp())) OR EXISTS(SELECT 1 FROM submissions b JOIN practice_sessions s ON s.id=b.session_id WHERE b.user_id=$1::text::uuid AND s.f8_managed AND b.status='running')`, user).Scan(&busy)
	if e != nil {
		return "", e
	}
	if busy {
		return "", errPracticeConflict
	}
	if r.Mode == "strict" {
		e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM code_reviews WHERE user_id=$1::text::uuid AND status IN ('queued','running') AND created_at>clock_timestamp()-interval '10 minutes') OR EXISTS(SELECT 1 FROM question_generation_attempts WHERE user_id=$1::text::uuid AND status='started' AND created_at>clock_timestamp()-interval '10 minutes') OR EXISTS(SELECT 1 FROM mentor_turns WHERE user_id=$1::text::uuid AND status='started' AND created_at>clock_timestamp()-interval '3 minutes') OR EXISTS(SELECT 1 FROM github_publish_jobs WHERE user_id=$1::text::uuid AND status='running' AND updated_at>clock_timestamp()-interval '10 minutes')`, user).Scan(&busy)
		if e != nil {
			return "", e
		}
		if busy {
			return "", errPracticeConflict
		}
	}
	var count int
	e = tx.QueryRow(ctx, `SELECT count(*) FROM practice_sessions WHERE user_id=$1::text::uuid AND f8_managed AND started_at>clock_timestamp()-interval '24 hours'`, user).Scan(&count)
	if e != nil {
		return "", e
	}
	if count >= 30 {
		return "", errPracticeBudget
	}
	// Only owner-visible validated F7 questions, verified reference and 5 valid cases (2 public, 3 hidden).
	var id string
	e = tx.QueryRow(ctx, `INSERT INTO practice_sessions(user_id,question_id,mode,expires_at,f8_managed) SELECT $1::text::uuid,q.id,$3::varchar,CASE WHEN $3::varchar='strict' THEN now()+make_interval(mins=>$4::int) ELSE NULL END,true FROM questions q JOIN programming_languages l ON l.id=q.language_id JOIN question_reference_solutions ref ON ref.question_id=q.id AND ref.is_verified WHERE q.id=$2::text::uuid AND q.requested_by=$1::text::uuid AND q.status='validated' AND l.is_active AND l.slug IN ('python','go','javascript') AND q.generation_metadata->>'contract_version'='f7-contract-v1' AND COALESCE(q.generation_metadata->>'execution_scope','private')=$5 AND (SELECT count(*) FROM question_test_cases t WHERE t.question_id=q.id)=5 AND (SELECT count(*) FROM question_test_cases t WHERE t.question_id=q.id AND NOT t.is_hidden)=2 AND NOT EXISTS(SELECT 1 FROM question_test_cases t WHERE t.question_id=q.id AND (t.timeout_ms>5000 OR t.memory_limit_mb>256 OR octet_length(t.input_data)>16384 OR octet_length(t.expected_output)>16384)) RETURNING id::text`, user, r.QuestionID, r.Mode, r.DurationMinutes, a.practiceScope()).Scan(&id)
	if e != nil {
		return "", e
	}
	return id, tx.Commit(ctx)
}

const practiceProjection = `jsonb_build_object('id',s.id,'question_id',s.question_id,'title',q.title,'language',l.slug,'mode',s.mode,'execution_scope',COALESCE(q.generation_metadata->>'execution_scope','private'),'status',s.status,'started_at',s.started_at,'expires_at',s.expires_at,'completed_at',s.completed_at,'server_now',clock_timestamp(),'remaining_seconds',CASE WHEN s.expires_at IS NULL THEN NULL WHEN s.status<>'active' THEN 0 ELSE GREATEST(0,CEIL(EXTRACT(EPOCH FROM s.expires_at-clock_timestamp())))::bigint END,'hints_used',s.hints_used,'submission',(SELECT jsonb_build_object('id',b.id,'status',b.status,'verdict',b.verdict,'passed',(SELECT count(*) FROM submission_test_results r WHERE r.submission_id=b.id AND r.status='passed'),'total',(SELECT count(*) FROM submission_test_results r WHERE r.submission_id=b.id),'runtime_ms',b.runtime_ms,'memory_kb',b.memory_kb,'submitted_at',b.submitted_at,'completed_at',b.completed_at) FROM submissions b WHERE b.session_id=s.id AND b.user_id=s.user_id ORDER BY b.submitted_at DESC,b.id DESC LIMIT 1))`
const practiceJoins = ` FROM practice_sessions s JOIN questions q ON q.id=s.question_id AND q.requested_by=s.user_id JOIN programming_languages l ON l.id=q.language_id `

func (a *API) readPractice(ctx context.Context, user, id string) ([]byte, error) {
	var data []byte
	e := a.pool.QueryRow(ctx, `SELECT `+practiceProjection+practiceJoins+` WHERE s.user_id=$1::text::uuid AND s.id=$2::text::uuid AND s.f8_managed`, user, id).Scan(&data)
	return data, e
}
func practiceError(c *gin.Context, e error) {
	switch {
	case errors.Is(e, pgx.ErrNoRows):
		fail(c, 404, "practice session or eligible question not found")
	case errors.Is(e, errPracticeConflict):
		fail(c, 409, "practice session unavailable or another operation active")
	case errors.Is(e, errPracticeBudget):
		fail(c, 429, "daily practice session budget exhausted")
	case errors.Is(e, errPracticeInvalid):
		fail(c, 400, "invalid practice configuration")
	default:
		fail(c, 503, "practice storage unavailable")
	}
}
func (a *API) startPractice(c *gin.Context) {
	u, release, ok := a.admitWithRunner(c, a.practiceRunner() != nil)
	if !ok {
		return
	}
	defer release()
	var r practiceStart
	if !decodeRequest(c, &r) {
		return
	}
	if !a.practiceModeAllowed(r.Mode) {
		fail(c, 400, "cloud learning supports guided mode only; strict requires private execution")
		return
	}
	if !r.valid() {
		fail(c, 400, "guided requires no timer; strict requires 5-120 minutes and valid question id")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	id, e := a.createPractice(ctx, u.ID, r)
	if e != nil {
		practiceError(c, e)
		return
	}
	b, e := a.readPractice(ctx, u.ID, id)
	if e != nil {
		c.JSON(201, gin.H{"id": id, "status": "active"})
		return
	}
	c.Data(201, "application/json", b)
}
func (a *API) listPractice(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if e := a.refreshPractice(ctx, u.ID); e != nil {
		practiceError(c, e)
		return
	}
	var b []byte
	e := a.pool.QueryRow(ctx, `SELECT jsonb_build_object('sessions',COALESCE(jsonb_agg(data ORDER BY started_at DESC,id DESC),'[]'::jsonb)) FROM (SELECT s.id,s.started_at,`+practiceProjection+` AS data`+practiceJoins+` WHERE s.user_id=$1::text::uuid AND s.f8_managed ORDER BY s.started_at DESC,s.id DESC LIMIT 50) h`, u.ID).Scan(&b)
	if e != nil {
		practiceError(c, e)
		return
	}
	c.Data(200, "application/json", b)
}
func (a *API) getPractice(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	id := c.Param("id")
	if !uuidPattern.MatchString(id) {
		fail(c, 400, "invalid session id")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if e := a.refreshPractice(ctx, u.ID); e != nil {
		practiceError(c, e)
		return
	}
	b, e := a.readPractice(ctx, u.ID, id)
	if e != nil {
		practiceError(c, e)
		return
	}
	c.Data(200, "application/json", b)
}
func (a *API) abandonPractice(c *gin.Context) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	id := c.Param("id")
	if !uuidPattern.MatchString(id) {
		fail(c, 400, "invalid session id")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if e := a.refreshPractice(ctx, u.ID); e != nil {
		practiceError(c, e)
		return
	}
	tag, e := a.pool.Exec(ctx, `UPDATE practice_sessions SET status='abandoned',completed_at=clock_timestamp() WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND f8_managed AND status='active' AND (expires_at IS NULL OR expires_at>clock_timestamp())`, id, u.ID)
	if e != nil {
		practiceError(c, e)
		return
	}
	if tag.RowsAffected() != 1 {
		_, e = a.readPractice(ctx, u.ID, id)
		if e != nil {
			practiceError(c, e)
		} else {
			practiceError(c, errPracticeConflict)
		}
		return
	}
	b, e := a.readPractice(ctx, u.ID, id)
	if e != nil {
		practiceError(c, e)
		return
	}
	c.Data(200, "application/json", b)
}
func (a *API) samplePractice(c *gin.Context) {
	u, release, ok := a.admitWithRunner(c, a.practiceRunner() != nil)
	if !ok {
		return
	}
	defer release()
	id := c.Param("id")
	var r practiceSample
	if !decodeRequest(c, &r) {
		return
	}
	if !a.practiceConsentAllowed(r.CloudConsent) {
		fail(c, 400, "external execution consent required for cloud learning")
		return
	}
	if !r.valid() || !uuidPattern.MatchString(id) {
		fail(c, 400, "invalid sample request")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	if e := a.refreshPractice(ctx, u.ID); e != nil {
		practiceError(c, e)
		return
	}
	var lang string
	var tc TestCase
	e := a.pool.QueryRow(ctx, `SELECT l.slug,t.id::text,t.case_number,t.input_data,t.expected_output,t.is_hidden,t.timeout_ms,t.memory_limit_mb`+practiceJoins+` JOIN question_test_cases t ON t.question_id=q.id WHERE s.id=$1::text::uuid AND s.user_id=$2::text::uuid AND s.f8_managed AND s.status='active' AND (s.expires_at IS NULL OR s.expires_at>clock_timestamp()) AND q.status='validated' AND l.is_active AND t.case_number=$3 AND NOT t.is_hidden AND COALESCE(q.generation_metadata->>'execution_scope','private')=$4 AND ($4<>'cloud_learning' OR s.mode='guided')`, id, u.ID, r.CaseNumber, a.practiceScope()).Scan(&lang, &tc.ID, &tc.Number, &tc.Input, &tc.Expected, &tc.Hidden, &tc.TimeoutMS, &tc.MemoryMB)
	if e != nil {
		practiceError(c, e)
		return
	}
	run, stop := context.WithTimeout(c.Request.Context(), 50*time.Second)
	defer stop()
	result, e := Evaluate(run, a.practiceRunner(), lang, r.Source, []TestCase{tc})
	if e != nil {
		engineError(c, e)
		return
	}
	cr := result.Cases[0]
	c.JSON(200, gin.H{"case_number": tc.Number, "status": cr.Status, "verdict": cr.Verdict, "stdout": cr.Result.Stdout, "stderr": cr.Result.Stderr, "expected_stdout": tc.Expected, "runtime_ms": cr.Result.RuntimeMS, "memory_kb": cr.Result.MemoryKB})
}

// At admission, atomically freeze code and consume the session before grading. Deadline is checked by PostgreSQL, not the client.
func (a *API) claimPractice(ctx context.Context, user, id, source string) (string, string, []TestCase, error) {
	if !uuidPattern.MatchString(id) || !validPracticeCode(source) {
		return "", "", nil, errPracticeInvalid
	}
	if e := a.refreshPractice(ctx, user); e != nil {
		return "", "", nil, e
	}
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return "", "", nil, e
	}
	defer tx.Rollback(context.Background())
	var qid, lang, status string
	e = tx.QueryRow(ctx, `SELECT q.id::text,l.slug,s.status`+practiceJoins+` WHERE s.id=$1::text::uuid AND s.user_id=$2::text::uuid AND s.f8_managed AND q.status='validated' AND l.is_active AND COALESCE(q.generation_metadata->>'execution_scope','private')=$3 AND ($3<>'cloud_learning' OR s.mode='guided') FOR UPDATE OF s`, id, user, a.practiceScope()).Scan(&qid, &lang, &status)
	if e != nil {
		return "", "", nil, e
	}
	if status != "active" {
		return "", "", nil, errPracticeConflict
	}
	rows, e := tx.Query(ctx, `SELECT id::text,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb FROM question_test_cases WHERE question_id=$1::text::uuid ORDER BY case_number LIMIT 6`, qid)
	if e != nil {
		return "", "", nil, e
	}
	cases := []TestCase{}
	hidden := 0
	for rows.Next() {
		var tc TestCase
		if e = rows.Scan(&tc.ID, &tc.Number, &tc.Input, &tc.Expected, &tc.Hidden, &tc.TimeoutMS, &tc.MemoryMB); e != nil {
			rows.Close()
			return "", "", nil, e
		}
		cases = append(cases, tc)
		if tc.Hidden {
			hidden++
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return "", "", nil, e
	}
	if len(cases) != 5 || hidden != 3 || ValidateCases(lang, source, cases) != nil {
		return "", "", nil, errPracticeInvalid
	}
	tag, e := tx.Exec(ctx, `UPDATE practice_sessions SET status='submitted',completed_at=clock_timestamp() WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND f8_managed AND status='active' AND (expires_at IS NULL OR expires_at>clock_timestamp())`, id, user)
	if e != nil {
		return "", "", nil, e
	}
	if tag.RowsAffected() != 1 {
		return "", "", nil, errPracticeConflict
	}
	var sid string
	e = tx.QueryRow(ctx, `INSERT INTO submissions(session_id,user_id,question_id,source_code,status) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,$4,'running') RETURNING id::text`, id, user, qid, source).Scan(&sid)
	if e != nil {
		return "", "", nil, e
	}
	if e = tx.Commit(ctx); e != nil {
		return "", "", nil, e
	}
	return sid, lang, cases, nil
}
func (a *API) failPracticeSubmission(user, sid string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, e := a.pool.Exec(ctx, `UPDATE submissions SET status='failed',error_message='grading_unavailable',completed_at=clock_timestamp() WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND status='running'`, sid, user); e != nil {
		log.Print("practice grading failure persistence unavailable")
	}
}
func (a *API) finishPractice(ctx context.Context, user, sid, session string, result Evaluation) (submissionSummary, error) {
	summary := submissionSummary{ID: sid, SessionID: session, Status: "completed", Verdict: result.Verdict, Passed: result.Passed, Total: result.Total, RuntimeMS: result.RuntimeMS, MemoryKB: result.MemoryKB}
	tx, e := a.pool.Begin(ctx)
	if e != nil {
		return summary, e
	}
	defer tx.Rollback(context.Background())
	var qid string
	e = tx.QueryRow(ctx, `UPDATE submissions SET status='completed',verdict=$4,runtime_ms=$5,memory_kb=$6,completed_at=clock_timestamp() WHERE id=$1::text::uuid AND user_id=$2::text::uuid AND session_id=$3::text::uuid AND status='running' RETURNING question_id::text`, sid, user, session, result.Verdict, result.RuntimeMS, result.MemoryKB).Scan(&qid)
	if e != nil {
		return summary, e
	}
	for _, cr := range result.Cases {
		var output *string
		if !cr.Case.Hidden {
			output = &cr.Result.Stdout
		}
		var reason *string
		if cr.Status == "error" {
			reason = &cr.Verdict
		}
		_, e = tx.Exec(ctx, `INSERT INTO submission_test_results(submission_id,question_id,test_case_id,status,actual_output,runtime_ms,memory_kb,error_message) VALUES($1::text::uuid,$2::text::uuid,$3::text::uuid,$4,$5,$6,$7,$8)`, sid, qid, cr.Case.ID, cr.Status, output, cr.Result.RuntimeMS, cr.Result.MemoryKB, reason)
		if e != nil {
			return summary, e
		}
	}
	return summary, tx.Commit(ctx)
}
func (a *API) finalPractice(c *gin.Context) {
	u, release, ok := a.admitWithRunner(c, a.practiceRunner() != nil)
	if !ok {
		return
	}
	defer release()
	id := c.Param("id")
	var r practiceCode
	if !decodeRequest(c, &r) {
		return
	}
	if !a.practiceConsentAllowed(r.CloudConsent) {
		fail(c, 400, "external execution consent required for cloud learning")
		return
	}
	if !uuidPattern.MatchString(id) || !validPracticeCode(r.Source) {
		fail(c, 400, "invalid submission")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	// Avoid consuming a session when the gateway is already known unavailable.
	e := a.practiceRunner().Ready(ctx)
	cancel()
	if e != nil {
		engineError(c, e)
		return
	}
	ctx, cancel = context.WithTimeout(c.Request.Context(), 5*time.Second)
	sid, lang, cases, e := a.claimPractice(ctx, u.ID, id, r.Source)
	cancel()
	if e != nil {
		practiceError(c, e)
		return
	}
	run, stop := context.WithTimeout(c.Request.Context(), 120*time.Second)
	result, e := Evaluate(run, a.practiceRunner(), lang, r.Source, cases)
	stop()
	if e != nil {
		a.failPracticeSubmission(u.ID, sid)
		c.JSON(503, gin.H{"error": "grading unavailable; final code locked", "submission_id": sid})
		return
	}
	save, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	summary, e := a.finishPractice(save, u.ID, sid, id, result)
	if e != nil {
		a.failPracticeSubmission(u.ID, sid)
		c.JSON(503, gin.H{"error": "grading outcome uncertain; check session", "submission_id": sid})
		return
	}
	c.JSON(201, summary)
}
