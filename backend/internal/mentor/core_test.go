package mentor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRequestValidation(t *testing.T) {
	good := `{"language":"python","kind":"explain","message":"What is a mutex?","consent_external_ai":true}`
	r, e := decodeRequest([]byte(good))
	if e != nil || r.ExplanationLanguage != "english" {
		t.Fatal(r, e)
	}
	for _, s := range []string{strings.Replace(good, "true", "false", 1), strings.Replace(good, "explain", "hint", 1), strings.Replace(good, "python", "rust", 1), strings.TrimSuffix(good, "}") + `,"language":"go"}`, strings.TrimSuffix(good, "}") + `,"hint_level":3}`, strings.TrimSuffix(good, "}") + `,"review_id":null}`, good + `{}`} {
		if _, e := decodeRequest([]byte(s)); e == nil {
			t.Fatal("accepted invalid", s)
		}
	}
}
func TestContextBudgetAndPrivacy(t *testing.T) {
	r := Request{Language: "python", Kind: "hint", Source: "print(1)", Message: "help"}
	s, e := buildContext(r, 2, "PUBLIC", []Message{{"user", strings.Repeat("é", 1000)}}, []Evidence{{"S1", "evidence", "heading"}})
	if e != nil || !json.Valid([]byte(s)) || !strings.Contains(s, `"hint_level":2`) || strings.Contains(s, "reference_solution") || strings.Contains(s, "expected_output") {
		t.Fatal(s, e)
	}
	if _, e = buildContext(r, 1, "", make([]Message, 5), nil); e == nil {
		t.Fatal("history bound")
	}
}
func TestCitationsAndHintOutput(t *testing.T) {
	ids, e := parseAnswer("Think about shared state [S1]. [S1] [S2]", 2, true)
	if e != nil || len(ids) != 2 {
		t.Fatal(ids, e)
	}
	for _, s := range []string{"[S0]", "[S3]", "[S01]", "```python\nprint(1)\n```", ""} {
		if _, e := parseAnswer(s, 2, true); e == nil {
			t.Fatal(s)
		}
	}
	if _, e := parseAnswer("No sources available", 0, false); e != nil {
		t.Fatal(e)
	}
}
