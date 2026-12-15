package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	execclient "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
)

var ErrInvalid = errors.New("invalid review request or model output")

type Case struct {
	Stdin    string `json:"stdin"`
	Expected string `json:"expected_stdout"`
}
type Request struct {
	Language            string `json:"language"`
	Source              string `json:"source_code"`
	ExplanationLanguage string `json:"explanation_language"`
	Consent             bool   `json:"consent_external_ai"`
	Verify              bool   `json:"verify_fix"`
	CloudConsent        bool   `json:"cloud_execution_consent,omitempty"`
	Cases               []Case `json:"verification_cases"`
}
type Finding struct {
	Category       string `json:"category"`
	Severity       string `json:"severity"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Recommendation string `json:"recommendation"`
	Start          *int   `json:"start_line"`
	End            *int   `json:"end_line"`
	Evidence       []int  `json:"sources"`
}
type Analysis struct {
	Summary        string    `json:"summary"`
	Quality        *float64  `json:"quality_score"`
	Time           string    `json:"time_complexity"`
	Space          string    `json:"space_complexity"`
	Findings       []Finding `json:"findings"`
	Corrected      string    `json:"corrected_code"`
	FixExplanation string    `json:"fix_explanation"`
}
type Static struct {
	Rule       string `json:"rule"`
	Line       int    `json:"line"`
	Message    string `json:"message"`
	Confidence string `json:"confidence"`
}
type Verification struct {
	Status         string `json:"status"`
	Total          int    `json:"tests_total"`
	Passed         int    `json:"tests_passed"`
	BaselinePassed int    `json:"baseline_passed"`
	BaselineTested int    `json:"baseline_tested"`
	FixTested      int    `json:"fix_tested"`
	Reason         string `json:"reason"`
	Executor       string `json:"executor,omitempty"`
}

func oneOf(s string, vals ...string) bool {
	for _, v := range vals {
		if s == v {
			return true
		}
	}
	return false
}
func textOK(s string, n int) bool {
	return utf8.ValidString(s) && len(s) <= n && !strings.ContainsRune(s, 0)
}
func nonempty(s string, n int) bool { return textOK(s, n) && strings.TrimSpace(s) != "" }
func (r *Request) Validate() error {
	if r.ExplanationLanguage == "" {
		r.ExplanationLanguage = "english"
	}
	if !oneOf(r.Language, "go", "python", "javascript") || !oneOf(r.ExplanationLanguage, "english", "telgish") || !r.Consent || !nonempty(r.Source, 10000) || len(r.Cases) > 2 || r.Verify != (len(r.Cases) > 0) || (r.CloudConsent && !r.Verify) {
		return ErrInvalid
	}
	for _, c := range r.Cases {
		if !textOK(c.Stdin, 2048) || !textOK(c.Expected, 2048) {
			return ErrInvalid
		}
	}
	return nil
}
func decodeStrict(s string, out any) error {
	// Reject duplicate object keys at all nesting levels before typed decode.
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var scan func(int) error
	scan = func(depth int) error {
		if depth > 20 {
			return ErrInvalid
		}
		t, e := d.Token()
		if e != nil {
			return e
		}
		switch t {
		case json.Delim('{'):
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				if e != nil {
					return e
				}
				key, ok := k.(string)
				if !ok || seen[key] {
					return ErrInvalid
				}
				seen[key] = true
				if e = scan(depth + 1); e != nil {
					return e
				}
			}
			_, e = d.Token()
			return e
		case json.Delim('['):
			for d.More() {
				if e = scan(depth + 1); e != nil {
					return e
				}
			}
			_, e = d.Token()
			return e
		}
		return nil
	}
	if e := scan(0); e != nil {
		return ErrInvalid
	}
	if _, e := d.Token(); e != io.EOF {
		return ErrInvalid
	}
	d = json.NewDecoder(strings.NewReader(s))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil {
		return ErrInvalid
	}
	return nil
}
func Parse(s, source string, hits int) (Analysis, error) {
	var a Analysis
	if len(s) > 16000 || decodeStrict(s, &a) != nil || !nonempty(a.Summary, 2000) || a.Quality == nil || math.IsNaN(*a.Quality) || *a.Quality < 0 || *a.Quality > 100 || !nonempty(a.Time, 100) || !nonempty(a.Space, 100) || a.Findings == nil || len(a.Findings) > 8 || !textOK(a.Corrected, 10000) || !textOK(a.FixExplanation, 2000) {
		return Analysis{}, ErrInvalid
	}
	if (a.Corrected == "") != (a.FixExplanation == "") || (a.Corrected != "" && (!nonempty(a.Corrected, 10000) || !nonempty(a.FixExplanation, 2000) || strings.TrimSpace(a.Corrected) == strings.TrimSpace(source))) {
		return Analysis{}, ErrInvalid
	}
	lines := strings.Count(source, "\n") + 1
	for _, f := range a.Findings {
		if !oneOf(f.Category, "bug", "security", "performance", "readability", "maintainability", "complexity", "best_practice") || !oneOf(f.Severity, "info", "low", "medium", "high", "critical") || !nonempty(f.Title, 200) || !nonempty(f.Description, 2000) || !nonempty(f.Recommendation, 2000) || f.Evidence == nil || len(f.Evidence) > hits {
			return Analysis{}, ErrInvalid
		}
		if (f.Start != nil && (*f.Start < 1 || *f.Start > lines)) || (f.End != nil && (f.Start == nil || *f.End < *f.Start || *f.End > lines)) {
			return Analysis{}, ErrInvalid
		}
		seen := map[int]bool{}
		for _, n := range f.Evidence {
			if n < 1 || n > hits || seen[n] {
				return Analysis{}, ErrInvalid
			}
			seen[n] = true
		}
	}
	return a, nil
}

var pyMutable = regexp.MustCompile(`^\s*(?:async\s+)?def\s+\w+\s*\([^#]*=\s*(?:\[|\{|list\(|dict\(|set\()`)
var pyExcept = regexp.MustCompile(`^\s*except\s*:`)
var jsEval = regexp.MustCompile(`^\s*(?:eval\s*\(|(?:const|let|var)\s+\w+\s*=\s*eval\s*\()`)
var jsVar = regexp.MustCompile(`^\s*var\s+\w+`)

func StaticAnalyze(lang, src string) []Static {
	out := []Static{}
	add := func(rule string, line int, msg, conf string) {
		if len(out) < 12 {
			out = append(out, Static{rule, line, msg, conf})
		}
	}
	if lang == "go" {
		fs := token.NewFileSet()
		f, e := parser.ParseFile(fs, "review.go", src, parser.AllErrors)
		if e != nil {
			add("go_parse", 0, "Go parser rejected this complete file; snippets may require package/import context.", "parser")
			return out
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				for _, lhs := range x.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Name == "_" {
						add("go_blank_assignment", fs.Position(x.Pos()).Line, "A value is discarded; check whether an error or result needs handling.", "heuristic")
						break
					}
				}
			case *ast.ForStmt:
				if x.Cond == nil {
					add("go_unconditional_loop", fs.Position(x.Pos()).Line, "Unconditional loop: verify a termination or cancellation path.", "heuristic")
				}
			case *ast.CallExpr:
				if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "panic" {
					add("go_panic", fs.Position(x.Pos()).Line, "Check whether this panic should be a returned error.", "heuristic")
				}
			}
			return len(out) < 12
		})
		return out
	}
	for i, line := range strings.Split(src, "\n") {
		if lang == "python" {
			if pyMutable.MatchString(line) {
				add("python_mutable_default", i+1, "Possible mutable default argument; consider None and initialize inside the function.", "heuristic")
			}
			if pyExcept.MatchString(line) {
				add("python_bare_except", i+1, "Bare except may swallow cancellation or termination; catch specific exceptions.", "heuristic")
			}
		}
		if lang == "javascript" {
			if jsEval.MatchString(line) {
				add("js_eval", i+1, "Possible dynamic eval: avoid executing untrusted strings.", "heuristic")
			}
			if jsVar.MatchString(line) {
				add("js_var", i+1, "Consider block-scoped let or const where appropriate.", "heuristic")
			}
		}
	}
	return out
}
func BuildGeneration(r Request, stat []Static, hits []ai.RAGHit, user string) (ai.GenerationRequest, error) {
	// Source is untrusted. Expected outputs and stdin are deliberately not sent to providers.
	type evidence struct {
		ID      int    `json:"id"`
		Heading string `json:"heading"`
		Content string `json:"content"`
	}
	e := []evidence{}
	for i, h := range hits {
		e = append(e, evidence{i + 1, h.Heading, h.Content})
	}
	data, err := json.Marshal(map[string]any{"language": r.Language, "static_signals": stat, "sources": e})
	if err != nil || len(data)+len(r.Source) > 32768 {
		return ai.GenerationRequest{}, ErrInvalid
	}
	return ai.GenerationRequest{Task: "code_review", UserInput: r.Source, Context: string(data), ExplanationLanguage: r.ExplanationLanguage, Output: "json", MaxOutputTokens: 2048, UserID: user}, nil
}

type Runner interface {
	Execute(context.Context, execclient.Request) (execclient.Result, error)
}

func Verify(ctx context.Context, runner Runner, r Request, corrected string) Verification {
	v := Verification{Status: "unverified", Reason: "not_requested"}
	if !r.Verify {
		return v
	}
	if corrected == "" {
		v.Reason = "no_suggestion"
		return v
	}
	if runner == nil {
		v.Status = "unavailable"
		v.Reason = "executor_disabled"
		return v
	}
	v.Total = len(r.Cases)
	run := func(src string, c Case) (bool, error) {
		res, e := runner.Execute(ctx, execclient.Request{Language: r.Language, SourceCode: src, Stdin: c.Stdin, TimeoutMS: 3000, MemoryMB: 256})
		if e != nil {
			return false, e
		}
		if !oneOf(res.Verdict, "success", "compilation_error", "runtime_error", "time_limit_exceeded", "output_limit_exceeded", "memory_limit_exceeded") {
			return false, fmt.Errorf("unknown verdict")
		}
		return res.Verdict == "success" && res.Stdout == c.Expected, nil
	}
	for _, c := range r.Cases {
		ok, e := run(r.Source, c)
		if e != nil {
			v.Status = "unavailable"
			v.Reason = "baseline_infrastructure_failure"
			return v
		}
		v.BaselineTested++
		if ok {
			v.BaselinePassed++
		}
	}
	for _, c := range r.Cases {
		ok, e := run(corrected, c)
		if e != nil {
			v.Status = "unavailable"
			v.Reason = "fix_infrastructure_failure"
			return v
		}
		v.FixTested++
		if ok {
			v.Passed++
		}
	}
	if v.Passed == v.Total {
		v.Status = "passed"
		v.Reason = "all_supplied_cases_passed"
	} else {
		v.Status = "failed"
		v.Reason = "supplied_case_failed"
	}
	return v
}
