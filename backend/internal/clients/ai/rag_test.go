package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRAGClient(t *testing.T) {
	token := strings.Repeat("ab", 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing auth")
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/internal/rag/status":
			w.Write([]byte(`{"status":"indexed","chunks":3,"model":"bge","revision":"1"}`))
		case "/internal/rag/retrieve":
			w.Write([]byte(`{"hits":[{"chunk_id":"id","document_url":"https://example.invalid/","content":"mutex","rank":1,"similarity":0.9}]}`))
		case "/internal/rag/answer":
			w.Write([]byte(`{"status":"insufficient_context","answer":null,"citations":[]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c, e := NewLLM(srv.URL, token)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	ctx := context.Background()
	s, e := c.RAGStatus(ctx)
	if e != nil || s.Chunks != 3 {
		t.Fatalf("status %v %v", s, e)
	}
	hits, e := c.Retrieve(ctx, RAGQuery{Query: "mutex", Language: "go"})
	if e != nil || len(hits) != 1 {
		t.Fatalf("hits %v %v", hits, e)
	}
	a, e := c.GroundedAnswer(ctx, RAGAsk{RAGQuery: RAGQuery{Query: "unknown", Language: "go"}})
	if e != nil || a.Status != "insufficient_context" {
		t.Fatalf("answer %v %v", a, e)
	}
}
