package question

import (
	"context"
	"errors"
	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	ec "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
	"strings"
	"testing"
)

func TestServerCasesAllVariants(t *testing.T) {
	for _, top := range Topics {
		for p := top.Min; p <= top.Max; p++ {
			c := NewContract(top, p)
			for repeat := 0; repeat < 25; repeat++ {
				cases, e := ServerCases(c)
				if e != nil || len(cases) != 5 {
					t.Fatalf("%s %d: %v", top.ID, p, e)
				}
				seen, outputs := map[string]bool{}, map[string]bool{}
				for i, tc := range cases {
					if tc.Hidden != (i >= 2) || tc.Number != i+1 || seen[tc.Input] {
						t.Fatal("invalid case identity")
					}
					seen[tc.Input] = true
					a, e := parseInput(tc.Input)
					if e != nil || tc.Expected != Oracle(c, a) {
						t.Fatal("oracle mismatch")
					}
					outputs[tc.Expected] = true
				}
				if len(outputs) < 2 {
					t.Fatal("constant output suite")
				}
			}
		}
	}
}
func TestReferenceOnlyAnswer(t *testing.T) {
	c := NewContract(Topics[0], 2)
	for _, s := range []string{"", "  ", "```go\npackage main\n```", "~~~python", "x\x00y", strings.Repeat("x", 8001)} {
		if _, e := ParseReference(s, c); e == nil {
			t.Fatal("accepted malformed source")
		}
	}
	cand, e := ParseReference("print(1)\n", c)
	if e != nil || cand.Reference != "print(1)" || cand.Title != c.PublicTitle() {
		t.Fatal(cand, e)
	}
	r := Request{Language: "python", Topic: c.Topic, Difficulty: "easy", Consent: true}
	gen, e := BuildGeneration(r, c, []ai.RAGHit{}, "fixture")
	if e != nil || !strings.Contains(gen.UserInput, "reference program") || strings.Contains(gen.Context, "test_cases") {
		t.Fatal("unexpected prompt")
	}
	cases, e := ServerCases(c)
	if e != nil {
		t.Fatal(e)
	}
	good := mockRunner{func(r ec.Request) (ec.Result, error) {
		a, _ := parseInput(r.Stdin)
		return ec.Result{Verdict: "success", Stdout: Oracle(c, a) + "\n"}, nil
	}}
	if e = ValidateReference(context.Background(), good, "python", cand, cases); e != nil {
		t.Fatal(e)
	}
	bad := mockRunner{func(r ec.Request) (ec.Result, error) { return ec.Result{Verdict: "success", Stdout: "0"}, nil }}
	if e = ValidateReference(context.Background(), bad, "python", cand, cases); !errors.Is(e, ErrReference) {
		t.Fatal("incorrect reference accepted", e)
	}
}
