package review

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	ec "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"strings"
	"testing"
)

func validRequest() Request {
	return Request{Language: "python", Source: "def f(x=[]):\n    return x\n", Consent: true}
}
func validAnalysis() Analysis {
	q := 70.0
	one := 1
	return Analysis{Summary: "Possible shared default", Quality: &q, Time: "O(1)", Space: "O(1)", Findings: []Finding{{Category: "bug", Severity: "medium", Title: "Mutable default", Description: "Shared list", Recommendation: "Use None", Start: &one, End: &one, Evidence: []int{1}}}, Corrected: "def f(x=None):\n    return [] if x is None else x\n", FixExplanation: "Create new list"}
}
func TestRequestValidation(t *testing.T) {
	r := validRequest()
	if r.Validate() != nil || r.ExplanationLanguage != "english" {
		t.Fatal(r)
	}
	r.Consent = false
	if r.Validate() == nil {
		t.Fatal("missing consent accepted")
	}
	r = validRequest()
	r.Cases = []Case{{}}
	if r.Validate() == nil {
		t.Fatal("cases without execution opt-in")
	}
	r.Verify = true
	if r.Validate() != nil {
		t.Fatal("valid case rejected")
	}
	r.Cases = make([]Case, 3)
	if r.Validate() == nil {
		t.Fatal("case limit")
	}
	r = validRequest()
	r.Language = "rust"
	if r.Validate() == nil {
		t.Fatal("unverified language")
	}
}
func TestStrictModelValidation(t *testing.T) {
	a := validAnalysis()
	raw, _ := json.Marshal(a)
	if _, e := Parse(string(raw), validRequest().Source, 1); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{strings.Replace(string(raw), `"sources":[1]`, `"sources":[2]`, 1), strings.Replace(string(raw), `"start_line":1`, `"start_line":99`, 1), strings.Replace(string(raw), `"severity":"medium"`, `"severity":"fatal"`, 1), strings.Replace(string(raw), `"quality_score":70`, `"quality_score":101`, 1), strings.Replace(string(raw), `"summary":`, `"summary":"duplicate","summary":`, 1), string(raw) + " {}", `{"summary":"empty"}`, strings.Replace(string(raw), `"summary":`, `"unknown":true,"summary":`, 1)} {
		if _, e := Parse(bad, validRequest().Source, 1); e == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	if _, e := Parse(string(raw), validRequest().Source, 0); e == nil {
		t.Fatal("citation without evidence")
	}
}
func TestStaticSignals(t *testing.T) {
	for _, x := range []struct{ lang, source, rule string }{{"python", "def f(x=[]):\n    return x", "python_mutable_default"}, {"python", "try:\n    pass\nexcept:\n    pass", "python_bare_except"}, {"javascript", "const x = eval(input)", "js_eval"}, {"go", "package main\nfunc main(){for {}}", "go_unconditional_loop"}, {"go", "package main\nfunc {", "go_parse"}} {
		got := StaticAnalyze(x.lang, x.source)
		if len(got) == 0 || got[0].Rule != x.rule {
			t.Fatal(x, got)
		}
	}
	if got := StaticAnalyze("go", "package main\nfunc main(){}"); len(got) != 0 {
		t.Fatal(got)
	}
}
func TestPromptDoesNotExposeCases(t *testing.T) {
	r := validRequest()
	r.Verify = true
	r.Cases = []Case{{Stdin: "SECRET_TEST_INPUT", Expected: "SECRET_EXPECTED"}}
	g, e := BuildGeneration(r, StaticAnalyze(r.Language, r.Source), []ai.RAGHit{{Heading: "heading", Content: "evidence"}}, "user")
	if e != nil || g.Task != "code_review" || g.Output != "json" || strings.Contains(g.Context, "SECRET_") || !strings.Contains(g.Context, "evidence") {
		t.Fatal(g, e)
	}
}

type runnerFunc func(context.Context, ec.Request) (ec.Result, error)

func (f runnerFunc) Execute(c context.Context, r ec.Request) (ec.Result, error) { return f(c, r) }
func TestVerification(t *testing.T) {
	r := validRequest()
	r.Verify = true
	r.Cases = []Case{{Expected: "correct\n"}}
	fix := "print('correct')"
	runner := runnerFunc(func(_ context.Context, x ec.Request) (ec.Result, error) {
		if x.SourceCode == fix {
			return ec.Result{Verdict: "success", Stdout: "correct\n"}, nil
		}
		return ec.Result{Verdict: "success", Stdout: "wrong\n"}, nil
	})
	v := Verify(context.Background(), runner, r, fix)
	if v.Status != "passed" || v.Passed != 1 || v.BaselinePassed != 0 || v.BaselineTested != 1 {
		t.Fatal(v)
	}
	v = Verify(context.Background(), runner, r, "print('wrong')")
	if v.Status != "failed" || v.Passed != 0 {
		t.Fatal(v)
	}
	v = Verify(context.Background(), nil, r, fix)
	if v.Status != "unavailable" {
		t.Fatal(v)
	}
	v = Verify(context.Background(), runnerFunc(func(context.Context, ec.Request) (ec.Result, error) { return ec.Result{}, errors.New("outage") }), r, fix)
	if v.Status != "unavailable" || v.Passed != 0 {
		t.Fatal(v)
	}
	r.Verify = false
	v = Verify(context.Background(), runner, r, fix)
	if v.Status != "unverified" {
		t.Fatal(v)
	}
}
