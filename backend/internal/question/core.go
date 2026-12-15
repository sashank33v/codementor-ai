package question

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/sashank33v/codementor-ai/backend/internal/clients/ai"
	"github.com/sashank33v/codementor-ai/backend/internal/execution"
)

var ErrInvalid = errors.New("invalid question or generated candidate")
var ErrReference = errors.New("reference solution did not pass all cases")

type Topic struct {
	ID         string `json:"topic"`
	Difficulty string `json:"difficulty"`
	Min        int    `json:"min_parameter"`
	Max        int    `json:"max_parameter"`
}

var Topics = []Topic{
	{"sum_multiples", "easy", 2, 9}, {"count_above", "easy", -8, 8}, {"prefix_mod", "medium", 3, 19}, {"window_max", "medium", 2, 5}, {"max_adjusted_subarray", "hard", 1, 8}, {"longest_step_run", "hard", 1, 4},
}

type Request struct {
	Language     string `json:"language"`
	Topic        string `json:"topic"`
	Difficulty   string `json:"difficulty"`
	Consent      bool   `json:"consent_external_ai"`
	CloudConsent bool   `json:"cloud_execution_consent,omitempty"`
}

func (r Request) Validate() (Topic, error) {
	if !r.Consent || (r.Language != "go" && r.Language != "python" && r.Language != "javascript") {
		return Topic{}, ErrInvalid
	}
	for _, t := range Topics {
		if r.Topic == t.ID && r.Difficulty == t.Difficulty {
			return t, nil
		}
	}
	return Topic{}, ErrInvalid
}

type Contract struct {
	Topic       string `json:"topic"`
	Parameter   int    `json:"parameter"`
	Description string `json:"description"`
	Input       string `json:"input_format"`
	Output      string `json:"output_format"`
	Constraints string `json:"constraints"`
}

func NewContract(t Topic, p int) Contract {
	c := Contract{Topic: t.ID, Parameter: p, Input: "First line: integer n. Second line: n space-separated integers a_i.", Output: "Print one integer followed by a newline.", Constraints: "6 <= n <= 20; -20 <= a_i <= 20. Output must contain no extra labels or spaces."}
	switch t.ID {
	case "sum_multiples":
		c.Description = fmt.Sprintf("Given an integer array, calculate the sum of all elements divisible by %d. If none qualify, output 0.", p)
	case "count_above":
		c.Description = fmt.Sprintf("Given an integer array, count elements strictly greater than %d.", p)
	case "prefix_mod":
		c.Description = fmt.Sprintf("For each prefix of the array in order, output its sum modulo %d as a nonnegative remainder.", p)
		c.Output = "Print n nonnegative integers separated by one space, followed by a newline."
	case "window_max":
		c.Description = fmt.Sprintf("Find the maximum sum of any contiguous window of exactly %d elements.", p)
	case "max_adjusted_subarray":
		c.Description = fmt.Sprintf("Subtract %d from every array element. Find the maximum sum of any nonempty contiguous subarray of the adjusted array.", p)
	case "longest_step_run":
		c.Description = fmt.Sprintf("Find the length of the longest contiguous run in which each next element is at least %d greater than the previous element. A single element has length 1.", p)
	}
	return c
}

// Keep the public title server-owned so AI cannot accidentally reveal a hidden test or solution in it.
func (c Contract) PublicTitle() string {
	titles := map[string]string{"sum_multiples": "Sum of multiples", "count_above": "Count above a threshold", "prefix_mod": "Prefix remainders", "window_max": "Maximum fixed-window sum", "max_adjusted_subarray": "Maximum adjusted subarray", "longest_step_run": "Longest increasing-step run"}
	return fmt.Sprintf("%s (%d)", titles[c.Topic], c.Parameter)
}

func (c Contract) Fingerprint() string {
	h := sha256.Sum256([]byte(fmt.Sprintf("f7-contract-v1:%s:%d", c.Topic, c.Parameter)))
	return hex.EncodeToString(h[:])
}
func random(n int) (int, error) {
	if n <= 0 {
		return 0, ErrInvalid
	}
	v, e := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if e != nil {
		return 0, e
	}
	return int(v.Int64()), nil
}
func input(a []int) string {
	v := make([]string, len(a))
	for i, x := range a {
		v[i] = strconv.Itoa(x)
	}
	return fmt.Sprintf("%d\n%s\n", len(a), strings.Join(v, " "))
}
func parseInput(s string) ([]int, error) {
	if len(s) > 2048 || !utf8.ValidString(s) {
		return nil, ErrInvalid
	}
	f := strings.Fields(s)
	if len(f) < 1 {
		return nil, ErrInvalid
	}
	n, e := strconv.Atoi(f[0])
	if e != nil || n < 6 || n > 20 || len(f) != n+1 {
		return nil, ErrInvalid
	}
	a := make([]int, n)
	for i := range a {
		x, e := strconv.Atoi(f[i+1])
		if e != nil || x < -20 || x > 20 {
			return nil, ErrInvalid
		}
		a[i] = x
	}
	return a, nil
}
func Oracle(c Contract, a []int) string {
	p := c.Parameter
	total := 0
	switch c.Topic {
	case "sum_multiples":
		for _, x := range a {
			if x%p == 0 {
				total += x
			}
		}
	case "count_above":
		for _, x := range a {
			if x > p {
				total++
			}
		}
	case "prefix_mod":
		vals := make([]string, len(a))
		for i, x := range a {
			total += x
			vals[i] = strconv.Itoa((total%p + p) % p)
		}
		return strings.Join(vals, " ")
	case "window_max":
		best := -100000
		for i := 0; i+p <= len(a); i++ {
			s := 0
			for _, x := range a[i : i+p] {
				s += x
			}
			if s > best {
				best = s
			}
		}
		total = best
	case "max_adjusted_subarray":
		best := -100000
		for i := range a {
			s := 0
			for _, x := range a[i:] {
				s += x - p
				if s > best {
					best = s
				}
			}
		}
		total = best
	case "longest_step_run":
		total = 1
		run := 1
		for i := 1; i < len(a); i++ {
			if a[i]-a[i-1] >= p {
				run++
			} else {
				run = 1
			}
			if run > total {
				total = run
			}
		}
	}
	return strconv.Itoa(total)
}
func normalize(s string) string { return strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n") }

type GeneratedCase struct {
	Input    string  `json:"stdin"`
	Expected *string `json:"expected_stdout"`
}
type Candidate struct {
	Title     string          `json:"title"`
	Reference string          `json:"reference_solution"`
	Cases     []GeneratedCase `json:"test_cases"`
}

// Strict decode rejects duplicate keys (including nested objects), unknown fields, and trailing data.
func decode(s string, out any) error {
	if len(s) > 65536 || !utf8.ValidString(s) {
		return ErrInvalid
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var walk func(int) error
	walk = func(depth int) error {
		if depth > 16 {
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
				key, ok := k.(string)
				if e != nil || !ok || seen[key] {
					return ErrInvalid
				}
				seen[key] = true
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
			_, e = d.Token()
			return e
		case json.Delim('['):
			for d.More() {
				if e = walk(depth + 1); e != nil {
					return e
				}
			}
			_, e = d.Token()
			return e
		}
		return nil
	}
	if walk(0) != nil {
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
func Parse(s string, c Contract) (Candidate, []execution.TestCase, error) {
	var cand Candidate
	if decode(s, &cand) != nil || strings.TrimSpace(cand.Title) == "" || len(cand.Title) > 160 || strings.ContainsAny(cand.Title, "\r\n\x00") || strings.TrimSpace(cand.Reference) == "" || len(cand.Reference) > 8000 || strings.ContainsRune(cand.Reference, 0) || len(cand.Cases) != 3 {
		return cand, nil, ErrInvalid
	}
	cases := make([]execution.TestCase, 0, 5)
	seen := map[string]bool{}
	outputs := map[string]bool{}
	add := func(a []int, hidden bool) bool {
		in := input(a)
		if seen[in] {
			return false
		}
		seen[in] = true
		expected := Oracle(c, a)
		outputs[expected] = true
		cases = append(cases, execution.TestCase{Number: len(cases) + 1, Input: in, Expected: expected, Hidden: hidden, TimeoutMS: 2000, MemoryMB: 128})
		return true
	}
	for i, tc := range cand.Cases {
		a, e := parseInput(tc.Input)
		if e != nil || tc.Expected == nil || normalize(*tc.Expected) != Oracle(c, a) || !add(a, i >= 2) {
			return cand, nil, ErrInvalid
		}
	}
	// Independent hidden cases, never sent to the provider. Edge patterns vary in length and values.
	for j := 0; j < 2; j++ {
		added := false
		for tries := 0; tries < 40; tries++ {
			n0, e := random(10)
			if e != nil {
				return cand, nil, e
			}
			n := 6 + n0
			a := make([]int, n)
			for i := range a {
				v, e := random(5)
				if e != nil {
					return cand, nil, e
				}
				if j == 0 {
					a[i] = -20 + v
				} else {
					a[i] = 16 + v
				}
			}
			switch c.Topic {
			case "sum_multiples":
				for i := range a {
					if j == 0 {
						a[i] = -c.Parameter
					} else {
						a[i] = c.Parameter
					}
				}
			case "longest_step_run":
				if j == 0 {
					for i := range a {
						a[i] = 0
					}
				} else {
					for i := range a {
						a[i] = -20 + (i%6)*c.Parameter
					}
				}
			}
			if add(a, true) {
				added = true
				break
			}
		}
		if !added {
			return cand, nil, ErrInvalid
		}
	}
	if len(outputs) < 2 {
		return cand, nil, ErrInvalid
	}
	return cand, cases, nil
}
func BuildGeneration(r Request, c Contract, hits []ai.RAGHit, user string) (ai.GenerationRequest, error) {
	evidence := make([]map[string]string, 0, len(hits))
	for _, h := range hits {
		evidence = append(evidence, map[string]string{"heading": h.Heading, "excerpt": h.Content})
	}
	data, e := json.Marshal(map[string]any{"language": r.Language, "difficulty": r.Difficulty, "contract": c, "optional_reference_excerpts": evidence})
	if e != nil || len(data) > 24000 {
		return ai.GenerationRequest{}, ErrInvalid
	}
	return ai.GenerationRequest{Task: "question_generate", UserInput: "Write only the standalone reference program for the exact supplied contract.", Context: string(data), ExplanationLanguage: "english", Output: "json", MaxOutputTokens: 2048, UserID: user}, nil
}
func ValidateReference(ctx context.Context, runner execution.Runner, language string, cand Candidate, cases []execution.TestCase) error {
	if runner == nil || len(cases) != 5 {
		return ErrInvalid
	}
	result, e := execution.Evaluate(ctx, runner, language, cand.Reference, cases)
	if e != nil {
		return e
	}
	if result.Verdict != "accepted" || result.Passed != 5 || result.Total != 5 {
		return ErrReference
	}
	return nil
}
