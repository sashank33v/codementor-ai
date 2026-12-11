package execution

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	client "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"os"
	"testing"
	"time"
)

func TestPracticeStoreIntegration(t *testing.T) {
	url := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("test database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var user, other, q string
	for _, id := range []*string{&user, &other} {
		if e = pool.QueryRow(ctx, `INSERT INTO users(display_name) VALUES('F8 store fixture') RETURNING id::text`).Scan(id); e != nil {
			t.Fatal(e)
		}
		defer pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1::text::uuid`, *id)
	}
	e = pool.QueryRow(ctx, `INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1::text::uuid,id,'F8 fixture','sum_multiples','easy','fixture','test',repeat('a',64),'validated',now(),'{"contract_version":"f7-contract-v1"}'::jsonb FROM programming_languages WHERE slug='python' RETURNING id::text`, user).Scan(&q)
	if e != nil {
		t.Fatal(e)
	}
	for n := 1; n <= 5; n++ {
		if _, e = pool.Exec(ctx, `INSERT INTO question_test_cases(question_id,case_number,input_data,expected_output,is_hidden) VALUES($1::text::uuid,$2,'1','1',$3)`, q, n, n > 2); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = pool.Exec(ctx, `INSERT INTO question_reference_solutions(question_id,source_code,is_verified,verified_at) VALUES($1::text::uuid,'print(1)',true,now())`, q); e != nil {
		t.Fatal(e)
	}
	a := &API{pool: pool}
	r := practiceStart{q, "strict", 5}
	if _, e = a.createPractice(ctx, other, r); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("foreign question", e)
	}
	id, e := a.createPractice(ctx, user, r)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.createPractice(ctx, user, r); !errors.Is(e, errPracticeConflict) {
		t.Fatal("duplicate active session", e)
	}
	if _, e = a.readPractice(ctx, other, id); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("foreign session", e)
	}
	b, e := a.readPractice(ctx, user, id)
	if e != nil {
		t.Fatal(e)
	}
	var body map[string]any
	if e = json.Unmarshal(b, &body); e != nil {
		t.Fatal(e)
	}
	if body["mode"] != "strict" || body["status"] != "active" || body["remaining_seconds"].(float64) <= 0 {
		t.Fatal("timer projection")
	}
	if _, _, _, e = a.claimPractice(ctx, other, id, "print(1)"); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("foreign submit", e)
	}
	sid, lang, cases, e := a.claimPractice(ctx, user, id, "print(1)")
	if e != nil || lang != "python" || len(cases) != 5 {
		t.Fatal(lang, e)
	}
	if _, _, _, e = a.claimPractice(ctx, user, id, "print(1)"); !errors.Is(e, errPracticeConflict) {
		t.Fatal("duplicate final", e)
	}
	if _, e = a.createPractice(ctx, user, r); !errors.Is(e, errPracticeConflict) {
		t.Fatal("grading active", e)
	}
	result := Evaluation{Verdict: "accepted", Passed: 5, Total: 5}
	for _, tc := range cases {
		result.Cases = append(result.Cases, CaseResult{Case: tc, Result: client.Result{Stdout: "1\n"}, Status: "passed", Verdict: "accepted"})
	}
	if _, e = a.finishPractice(ctx, user, sid, id, result); e != nil {
		t.Fatal(e)
	}
	var hidden int
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM submission_test_results r JOIN question_test_cases t ON t.id=r.test_case_id WHERE r.submission_id=$1::text::uuid AND t.is_hidden AND r.actual_output IS NULL`, sid).Scan(&hidden); e != nil || hidden != 3 {
		t.Fatal(hidden, e)
	}
	id, e = a.createPractice(ctx, user, r)
	if e != nil {
		t.Fatal(e)
	}
	// Expire without sleeping. Preserve existing expiry > started constraint.
	if _, e = pool.Exec(ctx, `UPDATE practice_sessions SET started_at=now()-interval '6 minutes',expires_at=now()-interval '1 minute' WHERE id=$1::text::uuid`, id); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e = a.claimPractice(ctx, user, id, "print(1)"); !errors.Is(e, errPracticeConflict) {
		t.Fatal("expired claim", e)
	}
	var status string
	if e = pool.QueryRow(ctx, `SELECT status FROM practice_sessions WHERE id=$1::text::uuid`, id).Scan(&status); e != nil || status != "expired" {
		t.Fatal(status, e)
	}
	id, e = a.createPractice(ctx, user, practiceStart{q, "guided", 0})
	if e != nil {
		t.Fatal(e)
	}
	sid, _, _, e = a.claimPractice(ctx, user, id, "print(1)")
	if e != nil {
		t.Fatal(e)
	}
	a.failPracticeSubmission(user, sid)
	if e = pool.QueryRow(ctx, `SELECT status FROM submissions WHERE id=$1::text::uuid`, sid).Scan(&status); e != nil || status != "failed" {
		t.Fatal(status, e)
	}
}
