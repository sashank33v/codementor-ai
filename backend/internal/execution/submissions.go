package execution

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/sashank33v/codementor-ai/backend/internal/auth"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

type submissionSummary struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Verdict   string `json:"verdict"`
	Status    string `json:"status"`
	Passed    int    `json:"passed"`
	Total     int    `json:"total"`
	RuntimeMS *int64 `json:"runtime_ms"`
	MemoryKB  *int64 `json:"memory_kb"`
}

func (a *API) submit(c *gin.Context) {
	u, release, ok := a.admit(c)
	if !ok {
		return
	}
	defer release()
	var req struct {
		SessionID string `json:"session_id"`
		Source    string `json:"source_code"`
	}
	if !decodeRequest(c, &req) {
		return
	}
	if !uuidPattern.MatchString(req.SessionID) || !validSource(req.Source) {
		fail(c, 400, "invalid submission")
		return
	}
	lookup, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	var questionID, language string
	err := a.pool.QueryRow(lookup, `SELECT q.id::text,l.slug FROM practice_sessions s JOIN questions q ON q.id=s.question_id AND q.requested_by=s.user_id JOIN programming_languages l ON l.id=q.language_id WHERE s.id=$1::uuid AND s.user_id=$2::uuid AND s.mode='guided' AND NOT s.f8_managed AND s.status='active' AND (s.expires_at IS NULL OR s.expires_at>NOW()) AND NOT EXISTS(SELECT 1 FROM practice_sessions guard_session WHERE guard_session.user_id=s.user_id AND guard_session.mode='strict' AND guard_session.status='active' AND guard_session.expires_at>clock_timestamp()) AND q.status='validated' AND l.is_active`, req.SessionID, u.ID).Scan(&questionID, &language)
	if err != nil {
		cancel()
		if errors.Is(err, pgx.ErrNoRows) {
			fail(c, 404, "eligible practice session not found")
		} else {
			fail(c, 503, "submission unavailable")
		}
		return
	}
	rows, err := a.pool.Query(lookup, `SELECT id::text,case_number,input_data,expected_output,is_hidden,timeout_ms,memory_limit_mb FROM question_test_cases WHERE question_id=$1::uuid ORDER BY case_number LIMIT 6`, questionID)
	if err != nil {
		cancel()
		fail(c, 503, "test cases unavailable")
		return
	}
	cases := make([]TestCase, 0, MaxCases)
	for rows.Next() {
		var tc TestCase
		if err = rows.Scan(&tc.ID, &tc.Number, &tc.Input, &tc.Expected, &tc.Hidden, &tc.TimeoutMS, &tc.MemoryMB); err != nil {
			break
		}
		cases = append(cases, tc)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	cancel()
	if err != nil {
		fail(c, 503, "test cases unavailable")
		return
	}
	ctx, stop := context.WithTimeout(c.Request.Context(), 120*time.Second)
	defer stop()
	result, err := Evaluate(ctx, a.runner, language, req.Source, cases)
	if err != nil {
		engineError(c, err)
		return
	}
	// No database transaction or connection is held during code execution.
	// Claim the still-active session and store submission + all results atomically.
	save, finish := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer finish()
	tx, err := a.pool.Begin(save)
	if err != nil {
		fail(c, 503, "submission unavailable")
		return
	}
	defer func() {
		cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_ = tx.Rollback(cleanup)
	}()
	var claimed string
	err = tx.QueryRow(save, `UPDATE practice_sessions s SET status='submitted',completed_at=NOW() WHERE s.id=$1::uuid AND s.user_id=$2::uuid AND s.question_id=$3::uuid AND s.mode='guided' AND NOT s.f8_managed AND s.status='active' AND (s.expires_at IS NULL OR s.expires_at>clock_timestamp()) AND NOT EXISTS(SELECT 1 FROM practice_sessions guard_session WHERE guard_session.user_id=s.user_id AND guard_session.mode='strict' AND guard_session.status='active' AND guard_session.expires_at>clock_timestamp()) AND EXISTS (SELECT 1 FROM questions q WHERE q.id=s.question_id AND q.status='validated') RETURNING s.id::text`, req.SessionID, u.ID, questionID).Scan(&claimed)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, 409, "practice session no longer eligible")
		return
	}
	if err != nil {
		fail(c, 503, "submission unavailable")
		return
	}
	summary := submissionSummary{SessionID: claimed, Status: "completed", Verdict: result.Verdict, Passed: result.Passed, Total: result.Total, RuntimeMS: result.RuntimeMS, MemoryKB: result.MemoryKB}
	err = tx.QueryRow(save, `INSERT INTO submissions(session_id,user_id,question_id,source_code,status,verdict,runtime_ms,memory_kb,completed_at) VALUES($1::uuid,$2::uuid,$3::uuid,$4,'completed',$5,$6,$7,NOW()) RETURNING id::text`, claimed, u.ID, questionID, req.Source, result.Verdict, result.RuntimeMS, result.MemoryKB).Scan(&summary.ID)
	if err != nil {
		fail(c, 503, "submission unavailable")
		return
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
		_, err = tx.Exec(save, `INSERT INTO submission_test_results(submission_id,question_id,test_case_id,status,actual_output,runtime_ms,memory_kb,error_message) VALUES($1::uuid,$2::uuid,$3::uuid,$4,$5,$6,$7,$8)`, summary.ID, questionID, cr.Case.ID, cr.Status, output, cr.Result.RuntimeMS, cr.Result.MemoryKB, reason)
		if err != nil {
			fail(c, 503, "submission unavailable")
			return
		}
	}
	if err = tx.Commit(save); err != nil {
		fail(c, 503, "submission outcome uncertain; check session before retrying")
		return
	}
	c.JSON(201, summary)
}
func (a *API) getSubmission(c *gin.Context)        { a.lookupSubmission(c, false) }
func (a *API) getSessionSubmission(c *gin.Context) { a.lookupSubmission(c, true) }
func (a *API) lookupSubmission(c *gin.Context, bySession bool) {
	u, ok := auth.CurrentUser(c)
	if !ok {
		fail(c, 401, "authentication required")
		return
	}
	id := c.Param("id")
	if !uuidPattern.MatchString(id) {
		fail(c, 400, "invalid submission ID")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	var s submissionSummary
	condition := "s.id=$1::uuid"
	if bySession {
		condition = "s.session_id=$1::uuid"
	}
	err := a.pool.QueryRow(ctx, `SELECT s.id::text,s.session_id::text,COALESCE(s.verdict,''),s.status,s.runtime_ms,s.memory_kb,(SELECT count(*) FROM submission_test_results r WHERE r.submission_id=s.id AND r.status='passed'),(SELECT count(*) FROM submission_test_results r WHERE r.submission_id=s.id) FROM submissions s WHERE `+condition+` AND s.user_id=$2::uuid ORDER BY s.submitted_at DESC LIMIT 1`, id, u.ID).Scan(&s.ID, &s.SessionID, &s.Verdict, &s.Status, &s.RuntimeMS, &s.MemoryKB, &s.Passed, &s.Total)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(c, 404, "submission not found")
		return
	}
	if err != nil {
		fail(c, 503, "submission unavailable")
		return
	}
	c.JSON(200, s)
}
