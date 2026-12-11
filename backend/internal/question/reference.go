package question

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/sashank33v/codementor-ai/backend/internal/execution"
)

// ServerCases keeps all case data independent of the model. The two visible
// arrays are disjoint from the three randomized hidden arrays by sign pattern.
func ServerCases(c Contract) ([]execution.TestCase, error) {
	valid := false
	for _, t := range Topics {
		if t.ID == c.Topic && c.Parameter >= t.Min && c.Parameter <= t.Max {
			valid = true
			break
		}
	}
	if !valid {
		return nil, ErrInvalid
	}
	arrays := [][]int{{-20, -9, -1, 0, 1, 9, 20}, {0, 0, 0, 0, 0, 0}}
	for kind := 0; kind < 3; kind++ {
		n, err := random(10)
		if err != nil {
			return nil, err
		}
		a := make([]int, 6+n)
		for i := range a {
			v, err := random(20)
			if err != nil {
				return nil, err
			}
			switch kind {
			case 0:
				a[i] = -(v + 1) // negative-only edge case
			case 1:
				a[i] = v + 1 // positive-only edge case
			case 2:
				if i%2 == 0 {
					a[i] = -(v + 1)
				} else {
					a[i] = v + 1
				}
			}
		}
		if kind == 1 {
			// Force informative outputs even for unlucky random samples.
			switch c.Topic {
			case "sum_multiples":
				a[0] = c.Parameter
			case "count_above":
				a[0] = 20
			case "prefix_mod":
				a[0] = 1
			case "window_max", "max_adjusted_subarray":
				a[0], a[1], a[2], a[3], a[4] = 20, 20, 20, 20, 20
			case "longest_step_run":
				a[0], a[1] = 1, 1+c.Parameter
			}
		}
		arrays = append(arrays, a)
	}
	cases := make([]execution.TestCase, 0, 5)
	seen, outputs := map[string]bool{}, map[string]bool{}
	for i, a := range arrays {
		in := input(a)
		if _, err := parseInput(in); err != nil || seen[in] {
			return nil, ErrInvalid
		}
		seen[in] = true
		out := Oracle(c, a)
		outputs[out] = true
		cases = append(cases, execution.TestCase{Number: i + 1, Input: in, Expected: out, Hidden: i >= 2, TimeoutMS: 2000, MemoryMB: 128})
	}
	if len(outputs) < 2 {
		return nil, fmt.Errorf("%w: case output diversity", ErrInvalid)
	}
	return cases, nil
}

// The F4 outer JSON schema is already strict. Its answer field now contains
// only executable source, never model-calculated test data or a second JSON object.
func ParseReference(s string, c Contract) (Candidate, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 8000 || !utf8.ValidString(s) || strings.ContainsRune(s, 0) || strings.HasPrefix(s, "```") || strings.HasPrefix(s, "~~~") {
		return Candidate{}, ErrInvalid
	}
	return Candidate{Title: c.PublicTitle(), Reference: s}, nil
}
