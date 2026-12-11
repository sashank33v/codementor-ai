package progress

import (
	"strings"
	"testing"
)

func TestParseFilter(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want Filter
	}{{"", Filter{30, "all"}}, {"days=7&language=go", Filter{7, "go"}}, {"language=python&days=90", Filter{90, "python"}}, {"days=30&language=javascript", Filter{30, "javascript"}}, {"language=all", Filter{30, "all"}}} {
		got, e := ParseFilter(tc.raw)
		if e != nil || got != tc.want {
			t.Fatalf("%q got %+v %v", tc.raw, got, e)
		}
	}
	for _, raw := range []string{"days=0", "days=-7", "days=07", "days=365", "days=7&days=30", "days=7&user_id=x", "language=rust", "language=", "days=7;language=go", "%", "language=go&language=all", strings.Repeat("x", 257)} {
		if _, e := ParseFilter(raw); e == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
func TestMistakeState(t *testing.T) {
	for _, v := range []string{"wrong_answer", "compilation_error", "runtime_error", "time_limit_exceeded", "memory_limit_exceeded"} {
		for _, s := range []string{"active", "improving", "resolved"} {
			r := StateRequest{"python", "sum_multiples", v, s}
			if e := r.Validate(); e != nil {
				t.Fatal(r, e)
			}
		}
	}
	for _, r := range []StateRequest{{"rust", "sum_multiples", "wrong_answer", "active"}, {"python", "a:b", "wrong_answer", "active"}, {"go", strings.Repeat("a", 101), "wrong_answer", "active"}, {"go", "x", "accepted", "active"}, {"go", "x", "runtime_error", "verified"}} {
		if r.Validate() == nil {
			t.Fatal("accepted", r)
		}
	}
}
func TestStrictStateJSON(t *testing.T) {
	good := `{"language":"go","topic":"prefix_mod","verdict":"wrong_answer","status":"resolved"}`
	if r, e := decodeState(strings.NewReader(good)); e != nil || r.Status != "resolved" {
		t.Fatal(r, e)
	}
	for _, s := range []string{`null`, `[]`, `{}`, good + `{}`, strings.Replace(good, `"go"`, `null`, 1), strings.Replace(good, `"go"`, `2`, 1), strings.Replace(good, `"go"`, `"go","language":"python"`, 1), strings.Replace(good, `"go"`, `"go","user_id":"x"`, 1), strings.Replace(good, `"status"`, `"Status"`, 1)} {
		if _, e := decodeState(strings.NewReader(s)); e == nil {
			t.Fatal("accepted", s)
		}
	}
}
