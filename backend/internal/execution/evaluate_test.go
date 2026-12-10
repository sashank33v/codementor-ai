package execution

import (
	"context"
	"errors"
	client "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"testing"
)

type fakeRunner struct {
	results []client.Result
	failAt  int
	calls   int
}

func (f *fakeRunner) Ready(context.Context) error { return nil }
func (f *fakeRunner) Execute(_ context.Context, _ client.Request) (client.Result, error) {
	f.calls++
	if f.calls == f.failAt {
		return client.Result{}, client.ErrUnavailable
	}
	return f.results[f.calls-1], nil
}
func tc(expected string) TestCase {
	return TestCase{Expected: expected, TimeoutMS: 2000, MemoryMB: 256}
}
func TestEvaluation(t *testing.T) {
	f := &fakeRunner{results: []client.Result{{Verdict: "success", Stdout: "42\r\n"}, {Verdict: "success", Stdout: "wrong\n"}, {Verdict: "time_limit_exceeded"}}}
	r, e := Evaluate(context.Background(), f, "python", "print(42)", []TestCase{tc("42"), tc("expected"), tc("anything")})
	if e != nil || r.Verdict != "wrong_answer" || r.Passed != 1 || r.Total != 3 || r.Cases[2].Status != "error" {
		t.Fatalf("%+v %v", r, e)
	}
}
func TestInfrastructureFailure(t *testing.T) {
	f := &fakeRunner{failAt: 1}
	r, e := Evaluate(context.Background(), f, "python", "print(42)", []TestCase{tc("42")})
	if !errors.Is(e, client.ErrUnavailable) || r.Total != 0 {
		t.Fatal("infrastructure failure counted as verdict")
	}
}
func TestCaseLimits(t *testing.T) {
	bad := tc("42")
	bad.MemoryMB = 1024
	f := &fakeRunner{}
	_, e := Evaluate(context.Background(), f, "python", "print(42)", []TestCase{bad})
	if !errors.Is(e, ErrInvalidCases) || f.calls != 0 {
		t.Fatal("invalid test executed")
	}
	if normalizeOutput(" 42\n") == normalizeOutput("42\n") {
		t.Fatal("significant whitespace ignored")
	}
}
