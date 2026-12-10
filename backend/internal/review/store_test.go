package review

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

func TestReviewStoreIntegration(t *testing.T) {
	url := os.Getenv("CODEMENTOR_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("test database not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, e := pgxpool.New(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	var schema bool
	if e = pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.columns WHERE table_name='code_reviews' AND column_name='review_metadata')`).Scan(&schema); e != nil || !schema {
		t.Fatal("migration 10 required", e)
	}
	var user, other string
	if e = pool.QueryRow(ctx, `INSERT INTO users(display_name) VALUES('F6 store fixture') RETURNING id::text`).Scan(&user); e != nil {
		t.Fatal(e)
	}
	defer pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1::text::uuid`, user)
	if e = pool.QueryRow(ctx, `INSERT INTO users(display_name) VALUES('F6 other fixture') RETURNING id::text`).Scan(&other); e != nil {
		t.Fatal(e)
	}
	defer pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1::text::uuid`, other)
	a := &API{pool: pool}
	r := validRequest()
	id, e := a.reserve(ctx, user, r)
	if e != nil {
		t.Fatal(e)
	}
	gen := ai.GenerationResponse{RequestID: "ffffffff-ffff-4fff-8fff-ffffffffffff", Provider: "gemini", Model: "mock", PromptVersion: "f6-review-v1"}
	an := validAnalysis()
	an.Findings[0].Evidence = []int{}
	// An invented citation must roll back findings, suggestions and completion.
	bad := validAnalysis()
	hit := ai.RAGHit{ChunkID: "ffffffff-ffff-4fff-8fff-ffffffffffff", Content: "synthetic", Rank: 1, Similarity: 0.9}
	if e = a.persist(ctx, id, user, r, nil, []ai.RAGHit{hit}, gen, bad, Verification{Status: "unverified"}, time.Millisecond); e == nil {
		t.Fatal("invented citation stored")
	}
	var count int
	if e = pool.QueryRow(ctx, `SELECT count(*) FROM review_findings WHERE review_id=$1::text::uuid`, id).Scan(&count); e != nil || count != 0 {
		t.Fatal("partial write", count, e)
	}
	if e = a.persist(ctx, id, user, r, StaticAnalyze(r.Language, r.Source), nil, gen, an, Verification{Status: "unverified", Reason: "not_requested"}, time.Millisecond); e != nil {
		t.Fatal(e)
	}
	data, e := a.read(ctx, user, id)
	if e != nil {
		t.Fatal(e)
	}
	var out struct {
		Status      string            `json:"status"`
		Findings    []Finding         `json:"findings"`
		Suggestions []json.RawMessage `json:"suggestions"`
	}
	if json.Unmarshal(data, &out) != nil || out.Status != "completed" || len(out.Findings) != 1 || len(out.Suggestions) != 1 {
		t.Fatal(string(data))
	}
	if _, e = a.read(ctx, other, id); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal("owner isolation failure", e)
	}
	for i := 0; i < 4; i++ {
		x, e := a.reserve(ctx, user, r)
		if e != nil {
			t.Fatal(e)
		}
		a.markFailed(x, user, "test_failure", nil, time.Now(), "")
	}
	if _, e = a.reserve(ctx, user, r); !errors.Is(e, errBudget) {
		t.Fatal("daily budget not enforced", e)
	}
}
