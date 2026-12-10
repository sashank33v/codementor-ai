package execution

import (
	"context"
	"errors"
	client "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"strings"
)

const MaxCases = 5

var ErrInvalidCases = errors.New("question test configuration unsupported")

type Runner interface {
	Execute(context.Context, client.Request) (client.Result, error)
	Ready(context.Context) error
}
type TestCase struct {
	ID                  string
	Number              int
	Input, Expected     string
	Hidden              bool
	TimeoutMS, MemoryMB int
}
type CaseResult struct {
	Case            TestCase
	Result          client.Result
	Status, Verdict string
}
type Evaluation struct {
	Verdict             string
	Passed, Total       int
	RuntimeMS, MemoryKB *int64
	Cases               []CaseResult
}

// Exact line-oriented comparison; normalize CRLF and one final newline only.
func normalizeOutput(s string) string {
	return strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
}
func dbVerdict(verdict string) string {
	switch verdict {
	case "compilation_error", "runtime_error", "time_limit_exceeded", "memory_limit_exceeded":
		return verdict
	default:
		return "runtime_error"
	}
}
func ValidateCases(language, source string, cases []TestCase) error {
	if len(cases) < 1 || len(cases) > MaxCases {
		return ErrInvalidCases
	}
	for _, tc := range cases {
		if len(tc.Expected) > 16384 || client.Validate(client.Request{Language: language, SourceCode: source, Stdin: tc.Input, TimeoutMS: tc.TimeoutMS, MemoryMB: tc.MemoryMB}) != nil {
			return ErrInvalidCases
		}
	}
	return nil
}
func Evaluate(ctx context.Context, runner Runner, language, source string, cases []TestCase) (Evaluation, error) {
	if err := ValidateCases(language, source, cases); err != nil {
		return Evaluation{}, err
	}
	result := Evaluation{Verdict: "accepted", Total: len(cases), Cases: make([]CaseResult, 0, len(cases))}
	for _, tc := range cases {
		if ctx.Err() != nil {
			return Evaluation{}, client.ErrUnavailable
		}
		r, err := runner.Execute(ctx, client.Request{Language: language, SourceCode: source, Stdin: tc.Input, TimeoutMS: tc.TimeoutMS, MemoryMB: tc.MemoryMB})
		if err != nil {
			return Evaluation{}, err
		}
		cr := CaseResult{Case: tc, Result: r, Status: "passed", Verdict: "accepted"}
		if r.Verdict != "success" {
			cr.Status = "error"
			cr.Verdict = dbVerdict(r.Verdict)
		} else if normalizeOutput(r.Stdout) != normalizeOutput(tc.Expected) {
			cr.Status = "failed"
			cr.Verdict = "wrong_answer"
		}
		if cr.Status == "passed" {
			result.Passed++
		} else if result.Verdict == "accepted" {
			result.Verdict = cr.Verdict
		}
		if r.RuntimeMS != nil && (result.RuntimeMS == nil || *r.RuntimeMS > *result.RuntimeMS) {
			result.RuntimeMS = r.RuntimeMS
		}
		if r.MemoryKB != nil && (result.MemoryKB == nil || *r.MemoryKB > *result.MemoryKB) {
			result.MemoryKB = r.MemoryKB
		}
		result.Cases = append(result.Cases, cr)
	}
	return result, nil
}
