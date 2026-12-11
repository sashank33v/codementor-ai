package question

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	"os"
	"testing"
	"time"
)

func TestQuestionStoreIntegration(t *testing.T) {
	url := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("test database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var user, other string
	for _, p := range []*string{&user, &other} {
		if e = pool.QueryRow(ctx, `INSERT INTO users(display_name) VALUES('F7 store fixture') RETURNING id::text`).Scan(p); e != nil {
			t.Fatal(e)
		}
		defer pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1::text::uuid`, *p)
	}
	a := &API{pool: pool}
	r := Request{Language: "python", Topic: "sum_multiples", Difficulty: "easy", Consent: true}
	top, _ := r.Validate()
	id, c, e := a.reserve(ctx, user, r, top)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.reserve(ctx, user, r, top); !errors.Is(e, errBusy) {
		t.Fatal("concurrent attempt accepted", e)
	}
	cand, e := ParseReference("print(1)", c)
	if e != nil {
		t.Fatal(e)
	}
	cases, e := ServerCases(c)
	if e != nil {
		t.Fatal(e)
	}
	gen := ai.GenerationResponse{RequestID: "ffffffff-ffff-4fff-8fff-ffffffffffff", Model: "mock", Provider: "gemini", PromptVersion: "f7-question-v2"}
	if _, e = a.publish(ctx, id, other, r, c, cand, cases, gen, nil); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("cross owner publication", e)
	}
	q, e := a.publish(ctx, id, user, r, c, cand, cases, gen, nil)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = a.publish(ctx, id, user, r, c, cand, cases, gen, nil); e == nil {
		t.Fatal("repeat publish")
	}
	body, e := a.read(ctx, user, q)
	if e != nil {
		t.Fatal(e)
	}
	var data map[string]any
	if e = json.Unmarshal(body, &data); e != nil {
		t.Fatal(e)
	}
	if data["status"] != "validated" || len(data["examples"].([]any)) != 2 || data["hidden_case_count"] != float64(3) {
		t.Fatal("invalid public data")
	}
	for _, field := range []string{"reference_solution", "source_code", "generation_metadata", "llm_request_id", "test_cases"} {
		if _, ok := data[field]; ok {
			t.Fatal("private field exposed", field)
		}
	}
	if _, e = a.read(ctx, other, q); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("owner isolation", e)
	}
	var total, hidden int
	var verified bool
	if e = pool.QueryRow(ctx, `SELECT count(*),count(*) FILTER(WHERE is_hidden) FROM question_test_cases WHERE question_id=$1::text::uuid`, q).Scan(&total, &hidden); e != nil || total != 5 || hidden != 3 {
		t.Fatal(total, hidden, e)
	}
	if e = pool.QueryRow(ctx, `SELECT is_verified FROM question_reference_solutions WHERE question_id=$1::text::uuid`, q).Scan(&verified); e != nil || !verified {
		t.Fatal(verified, e)
	}
	var session string
	if e = pool.QueryRow(ctx, `INSERT INTO practice_sessions(user_id,question_id,mode,expires_at) VALUES($1::text::uuid,$2::text::uuid,'strict',now()+interval '10 minutes') RETURNING id::text`, user, q).Scan(&session); e != nil {
		t.Fatal(e)
	}
	if _, _, e = a.reserve(ctx, user, r, top); !errors.Is(e, errStrict) {
		t.Fatal("strict guard", e)
	}
	if _, e = pool.Exec(ctx, `UPDATE practice_sessions SET status='abandoned',completed_at=now() WHERE id=$1::text::uuid`, session); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 4; i++ {
		x, variant, e := a.reserve(ctx, user, r, top)
		if e != nil || variant.Fingerprint() == c.Fingerprint() {
			t.Fatal("variant or reserve", e)
		}
		a.markFailed(x, user, "fixture_failure", "")
	}
	if _, _, e = a.reserve(ctx, user, r, top); !errors.Is(e, errBudget) {
		t.Fatal("budget", e)
	}
}
