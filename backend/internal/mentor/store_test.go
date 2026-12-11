package mentor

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

func TestMentorStoreIntegration(t *testing.T) {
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
	var user, other, q, sid, review string
	for _, id := range []*string{&user, &other} {
		if e = pool.QueryRow(ctx, `INSERT INTO users(display_name) VALUES('F9 store fixture') RETURNING id::text`).Scan(id); e != nil {
			t.Fatal(e)
		}
		defer pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1::text::uuid`, *id)
	}
	if e = pool.QueryRow(ctx, `INSERT INTO questions(requested_by,language_id,title,topic,difficulty,description,generation_model,fingerprint,status,validated_at,generation_metadata) SELECT $1::text::uuid,id,'F9 fixture','sum_multiples','easy','Public problem','test',repeat('a',64),'validated',now(),'{"contract_version":"f7-contract-v1"}'::jsonb FROM programming_languages WHERE slug='python' RETURNING id::text`, user).Scan(&q); e != nil {
		t.Fatal(e)
	}
	if e = pool.QueryRow(ctx, `INSERT INTO practice_sessions(user_id,question_id,mode,f8_managed) VALUES($1::text::uuid,$2::text::uuid,'guided',true) RETURNING id::text`, user, q).Scan(&sid); e != nil {
		t.Fatal(e)
	}
	a := &API{pool: pool}
	r := Request{Language: "python", Kind: "hint", Message: "Help", SessionID: sid, ExplanationLanguage: "english", Consent: true}
	if _, e = a.reserve(ctx, other, r); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("foreign session", e)
	}
	for n := 1; n <= 3; n++ {
		turn, e := a.reserve(ctx, user, r)
		if e != nil || turn.Level != n || turn.Public != "Public problem" {
			t.Fatal(turn, e)
		}
		if _, e = a.reserve(ctx, user, r); !errors.Is(e, errBudget) {
			t.Fatal("concurrent turn", e)
		}
		if n > 1 && len(turn.History) != 2*(n-1) {
			t.Fatal("history", turn.History)
		}
		var rid string
		if e = pool.QueryRow(ctx, `SELECT gen_random_uuid()::text`).Scan(&rid); e != nil {
			t.Fatal(e)
		}
		b, e := a.finish(ctx, user, r, turn, ai.GenerationResponse{RequestID: rid, Provider: "gemini", Model: "test", PromptVersion: "f9-mentor-v1"}, "Consider the invariant.", nil, nil)
		if e != nil || !json.Valid(b) {
			t.Fatal(string(b), e)
		}
		r.ConversationID = turn.Conversation
	}
	if _, e = a.reserve(ctx, user, r); !errors.Is(e, errConflict) {
		t.Fatal("fourth hint", e)
	}
	var hints, count int
	if e = pool.QueryRow(ctx, `SELECT hints_used FROM practice_sessions WHERE id=$1::text::uuid`, sid).Scan(&hints); e != nil || hints != 3 {
		t.Fatal(hints, e)
	}
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM mentor_messages WHERE user_id=$1::text::uuid AND conversation_id=$2::text::uuid`, user, r.ConversationID).Scan(&count); e != nil || count != 6 {
		t.Fatal(count, e)
	}
	if _, e = pool.Exec(ctx, `UPDATE practice_sessions SET status='abandoned',completed_at=now() WHERE id=$1::text::uuid`, sid); e != nil {
		t.Fatal(e)
	}
	if e = pool.QueryRow(ctx, `INSERT INTO code_reviews(user_id,language_id,source_code,status,summary,completed_at) SELECT $1::text::uuid,id,'print(1)','completed','Public review summary',now() FROM programming_languages WHERE slug='python' RETURNING id::text`, user).Scan(&review); e != nil {
		t.Fatal(e)
	}
	d := Request{Language: "python", Kind: "debug", Message: "Why?", ReviewID: review, ExplanationLanguage: "english", Consent: true}
	if _, e = a.reserve(ctx, other, d); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("foreign review", e)
	}
	turn, e := a.reserve(ctx, user, d)
	if e != nil || turn.Public != "Public review summary" {
		t.Fatal(turn, e)
	}
	a.markFailed(user, turn.ID, "test_failure")
	var status string
	if e = pool.QueryRow(ctx, `SELECT status FROM mentor_turns WHERE id=$1::text::uuid`, turn.ID).Scan(&status); e != nil || status != "failed" {
		t.Fatal(status, e)
	}
	if _, e = pool.Exec(ctx, `INSERT INTO practice_sessions(user_id,question_id,mode,expires_at,f8_managed) VALUES($1::text::uuid,$2::text::uuid,'strict',now()+interval '5 minutes',true)`, user, q); e != nil {
		t.Fatal(e)
	}
	if _, e = a.reserve(ctx, user, d); !errors.Is(e, errStrict) {
		t.Fatal("strict blocked", e)
	}
}
