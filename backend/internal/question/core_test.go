package question

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	ec "github.com/sashank33v/codementor-ai/backend/internal/clients/execution"
)

func fixture(c Contract) Candidate {
	a := Candidate{Title: "Array exercise", Reference: "print(1)"}
	for _, v := range [][]int{{-4, -3, -2, 0, 2, 4}, {1, 2, 3, 4, 5, 6}, {-10, -9, -8, -7, -6, -5}} {
		out := Oracle(c, v)
		a.Cases = append(a.Cases, GeneratedCase{Input: input(v), Expected: &out})
	}
	return a
}
func raw(c Candidate) string { b, _ := json.Marshal(c); return string(b) }
func TestContracts(t *testing.T) {
	a := []int{-4, -3, -2, 0, 2, 4}
	for _, x := range []struct {
		topic string
		p     int
		want  string
	}{{"sum_multiples", 2, "0"}, {"count_above", 0, "2"}, {"prefix_mod", 3, "2 2 0 0 2 0"}, {"window_max", 2, "6"}, {"max_adjusted_subarray", 2, "2"}, {"longest_step_run", 2, "4"}} {
		got := Oracle(Contract{Topic: x.topic, Parameter: x.p}, a)
		if got != x.want {
			t.Errorf("%s: %s != %s", x.topic, got, x.want)
		}
	}
}
func TestValidation(t *testing.T) {
	r := Request{Language: "python", Topic: "sum_multiples", Difficulty: "easy", Consent: true}
	top, e := r.Validate()
	if e != nil {
		t.Fatal(e)
	}
	for _, r := range []Request{{Language: "python", Topic: "sum_multiples", Difficulty: "hard", Consent: true}, {Language: "rust", Topic: "sum_multiples", Difficulty: "easy", Consent: true}, {Language: "python", Topic: "sum_multiples", Difficulty: "easy"}} {
		if _, e = r.Validate(); e == nil {
			t.Fatal("accepted invalid")
		}
	}
	if NewContract(top, 2).Fingerprint() == NewContract(top, 3).Fingerprint() {
		t.Fatal("variant fingerprints collide")
	}
}
func TestAllVariants(t *testing.T) {
	for _, top := range Topics {
		for p := top.Min; p <= top.Max; p++ {
			c := NewContract(top, p)
			_, cases, e := Parse(raw(fixture(c)), c)
			if e != nil || len(cases) != 5 {
				t.Fatalf("%s %d: %v", top.ID, p, e)
			}
			seen := map[string]bool{}
			for i, x := range cases {
				if x.Hidden != (i >= 2) || seen[x.Input] || x.Number != i+1 {
					t.Fatal("invalid cases")
				}
				seen[x.Input] = true
				a, e := parseInput(x.Input)
				if e != nil || x.Expected != Oracle(c, a) {
					t.Fatal("bad expected", x)
				}
			}
		}
	}
}
func TestRejectCandidate(t *testing.T) {
	c := NewContract(Topics[0], 2)
	f := fixture(c)
	valid := raw(f)
	for _, s := range []string{strings.Replace(valid, `"title":`, `"title":"duplicate","title":`, 1), strings.Replace(valid, `"title":`, `"unknown":1,"title":`, 1), valid + "{}", `{"title":"x"}`} {
		if _, _, e := Parse(s, c); e == nil {
			t.Fatal("invalid accepted")
		}
	}
	bad := "99999"
	f.Cases[0].Expected = &bad
	if _, _, e := Parse(raw(f), c); e == nil {
		t.Fatal("wrong expected accepted")
	}
	f = fixture(c)
	f.Cases[2] = f.Cases[0]
	if _, _, e := Parse(raw(f), c); e == nil {
		t.Fatal("duplicate case accepted")
	}
	f = fixture(c)
	f.Cases[0].Input = "6\n1 2 3 4 5 1000"
	if _, _, e := Parse(raw(f), c); e == nil {
		t.Fatal("out-of-bounds accepted")
	}
}
func TestGeneration(t *testing.T) {
	r := Request{Language: "go", Topic: "sum_multiples", Difficulty: "easy", Consent: true}
	g, e := BuildGeneration(r, NewContract(Topics[0], 2), []ai.RAGHit{{Heading: "example", Content: "evidence"}}, "test-user")
	if e != nil || g.Task != "question_generate" || g.Output != "json" || !strings.Contains(g.Context, "evidence") || strings.Contains(g.Context, "test_cases") {
		t.Fatal(g, e)
	}
}

type mockRunner struct {
	f func(ec.Request) (ec.Result, error)
}

func (m mockRunner) Execute(_ context.Context, r ec.Request) (ec.Result, error) { return m.f(r) }
func (m mockRunner) Ready(context.Context) error                                { return nil }
func TestReferenceGate(t *testing.T) {
	c := NewContract(Topics[0], 2)
	cand, cases, e := Parse(raw(fixture(c)), c)
	if e != nil {
		t.Fatal(e)
	}
	ok := mockRunner{func(r ec.Request) (ec.Result, error) {
		a, _ := parseInput(r.Stdin)
		return ec.Result{Verdict: "success", Stdout: Oracle(c, a) + "\n"}, nil
	}}
	if e = ValidateReference(context.Background(), ok, "python", cand, cases); e != nil {
		t.Fatal(e)
	}
	wrong := mockRunner{func(ec.Request) (ec.Result, error) { return ec.Result{Verdict: "success", Stdout: "99999"}, nil }}
	if e = ValidateReference(context.Background(), wrong, "python", cand, cases); !errors.Is(e, ErrReference) {
		t.Fatal(e)
	}
	down := mockRunner{func(ec.Request) (ec.Result, error) { return ec.Result{}, ec.ErrUnavailable }}
	if e = ValidateReference(context.Background(), down, "python", cand, cases); e == nil {
		t.Fatal("outage accepted")
	}
	if e = ValidateReference(context.Background(), nil, "python", cand, cases); e == nil {
		t.Fatal("nil accepted")
	}
}
