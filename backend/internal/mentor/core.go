package mentor

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"
)

var errInvalid = errors.New("invalid mentor input")
var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var citeRE = regexp.MustCompile(`\[S([0-9]+)\]`)

type Request struct {
	ConversationID      string `json:"conversation_id,omitempty"`
	Language            string `json:"language"`
	Kind                string `json:"kind"`
	Message             string `json:"message"`
	Source              string `json:"source_code,omitempty"`
	SessionID           string `json:"session_id,omitempty"`
	ReviewID            string `json:"review_id,omitempty"`
	ExplanationLanguage string `json:"explanation_language,omitempty"`
	Consent             bool   `json:"consent_external_ai"`
}

func textOK(s string, n int) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && len(s) <= n
}
func validID(s string) bool { return s == "" || uuidRE.MatchString(s) }
func (r *Request) validate() error {
	if r.ExplanationLanguage == "" {
		r.ExplanationLanguage = "english"
	}
	if !r.Consent || !validID(r.ConversationID) || !validID(r.SessionID) || !validID(r.ReviewID) || !textOK(r.Message, 2000) || strings.TrimSpace(r.Message) == "" || !textOK(r.Source, 6000) {
		return errInvalid
	}
	switch r.Language {
	case "go", "python", "javascript":
	default:
		return errInvalid
	}
	if r.ExplanationLanguage != "english" && r.ExplanationLanguage != "telgish" {
		return errInvalid
	}
	switch r.Kind {
	case "hint":
		if r.SessionID == "" || r.ReviewID != "" {
			return errInvalid
		}
	case "explain":
		if r.SessionID != "" || r.ReviewID != "" {
			return errInvalid
		}
	case "debug":
		if r.SessionID != "" {
			return errInvalid
		}
	default:
		return errInvalid
	}
	return nil
}

// Flat request schema; duplicate and unknown keys are rejected before decoding.
func decodeRequest(b []byte) (Request, error) {
	var r Request
	if !utf8.Valid(b) {
		return r, errInvalid
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return r, errInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		k, e := d.Token()
		if e != nil {
			return r, errInvalid
		}
		key, ok := k.(string)
		if !ok || seen[key] {
			return r, errInvalid
		}
		seen[key] = true
		var value json.RawMessage
		if d.Decode(&value) != nil || string(value) == "null" {
			return r, errInvalid
		}
	}
	if _, e = d.Token(); e != nil {
		return r, errInvalid
	}
	if _, e = d.Token(); e != io.EOF {
		return r, errInvalid
	}
	d = json.NewDecoder(strings.NewReader(string(b)))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil {
		return r, errInvalid
	}
	return r, r.validate()
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}
type Evidence struct {
	Label   string `json:"label"`
	Excerpt string `json:"excerpt"`
	Heading string `json:"heading"`
}
type PromptContext struct {
	Language      string     `json:"language"`
	Kind          string     `json:"kind"`
	HintLevel     int        `json:"hint_level,omitempty"`
	Source        string     `json:"source_code,omitempty"`
	PublicContext string     `json:"public_context,omitempty"`
	History       []Message  `json:"recent_history"`
	Sources       []Evidence `json:"sources"`
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
func buildContext(r Request, level int, public string, history []Message, evidence []Evidence) (string, error) {
	if len(history) > 4 || len(evidence) > 3 {
		return "", errInvalid
	}
	h := append([]Message{}, history...)
	for i := range h {
		h[i].Content = truncate(h[i].Content, 1000)
	}
	es := append([]Evidence{}, evidence...)
	for i := range es {
		es[i].Excerpt = truncate(es[i].Excerpt, 1800)
		es[i].Heading = truncate(es[i].Heading, 200)
	}
	data, e := json.Marshal(PromptContext{r.Language, r.Kind, level, r.Source, truncate(public, 3000), h, es})
	if e != nil || len(data)+len(r.Message) > 32768 {
		return "", errInvalid
	}
	return string(data), nil
}

// Citation IDs are validated, not semantic entailment. Hints must be prose, not fenced code.
func parseAnswer(s string, hits int, hint bool) ([]int, error) {
	if !textOK(s, 6000) || strings.TrimSpace(s) == "" || hint && strings.Contains(s, "```") {
		return nil, errInvalid
	}
	seen := map[int]bool{}
	ids := []int{}
	for _, m := range citeRE.FindAllStringSubmatch(s, -1) {
		var n int
		if _, e := fmt.Sscanf(m[1], "%d", &n); e != nil || n < 1 || n > hits || m[0] != fmt.Sprintf("[S%d]", n) {
			return nil, errInvalid
		}
		if !seen[n] {
			seen[n] = true
			ids = append(ids, n)
		}
	}
	return ids, nil
}
func retrievalQuery(r Request, public string) string {
	q := strings.Map(func(c rune) rune {
		if c < 32 || c > 126 {
			return ' '
		}
		return c
	}, r.Language+" "+r.Message+" "+public)
	return truncate(q, 400)
}
