package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestLLMClient(t *testing.T) {
	token := strings.Repeat("ab", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("credential missing")
		}
		if r.URL.Path == "/internal/llm/status" {
			fmt.Fprint(w, `{"status":"configured","providers":["gemini"]}`)
			return
		}
		if r.URL.Path != "/internal/llm/generate" || r.Method != "POST" {
			t.Error("unexpected request")
		}
		fmt.Fprint(w, `{"request_id":"test","provider":"gemini","model":"test-model","prompt_version":"f4-v1","text":null,"structured":{"answer":"42"},"usage":{"total_tokens":12},"attempts":[{"provider":"gemini","status":"success"}],"known_total_tokens":12,"usage_complete":true}`)
	}))
	defer server.Close()
	c, err := NewLLM(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	status, err := c.Status(context.Background())
	if err != nil || status.Status != "configured" {
		t.Fatal("status failure")
	}
	res, err := c.Generate(context.Background(), GenerationRequest{Task: "probe", UserInput: "20+22", Output: "json"})
	if err != nil || res.Structured == nil || res.Structured.Answer != "42" {
		t.Fatal("generation failure")
	}
}

func TestLLMFailures(t *testing.T) {
	for _, tt := range []struct {
		code int
		body string
		want error
	}{{429, "", ErrLLMBusy}, {503, "", ErrLLMUnavailable}, {422, "", ErrLLMRejected}, {302, "", ErrLLMUnavailable}, {200, "invalid", ErrLLMUnavailable}, {200, strings.Repeat("x", 262145), ErrLLMUnavailable}} {
		t.Run(fmt.Sprint(tt.code)+fmt.Sprint(len(tt.body)), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tt.code); fmt.Fprint(w, tt.body) }))
			defer server.Close()
			c, err := NewLLM(server.URL, strings.Repeat("ab", 32))
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			_, err = c.Generate(context.Background(), GenerationRequest{Task: "probe", UserInput: "test"})
			if !errors.Is(err, tt.want) {
				t.Fatalf("unexpected error %v", err)
			}
		})
	}
	if _, err := NewLLM("http://localhost", "short"); err == nil {
		t.Fatal("invalid token accepted")
	}
}

func TestLiveLLMStatus(t *testing.T) {
	url := os.Getenv("LLM_TEST_URL")
	if url == "" {
		t.Skip("live AI service not configured")
	}
	c, err := NewLLM(url, os.Getenv("LLM_INTERNAL_TOKEN"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s, err := c.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("LLM service status: %s; configured providers: %v", s.Status, s.Providers)
}
