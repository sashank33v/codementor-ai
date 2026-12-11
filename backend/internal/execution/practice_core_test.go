package execution

import (
	"strings"
	"testing"
)

func TestPracticeStartValidation(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	for _, c := range []struct {
		r    practiceStart
		want bool
	}{
		{practiceStart{id, "guided", 0}, true}, {practiceStart{id, "guided", 5}, false}, {practiceStart{id, "strict", 5}, true}, {practiceStart{id, "strict", 120}, true}, {practiceStart{id, "strict", 4}, false}, {practiceStart{id, "strict", 121}, false}, {practiceStart{id, "strict", 0}, false}, {practiceStart{id, "auto", 10}, false}, {practiceStart{"bad", "guided", 0}, false},
	} {
		if c.r.valid() != c.want {
			t.Fatalf("unexpected result: %+v", c)
		}
	}
}
func TestPracticeCodeValidation(t *testing.T) {
	for _, s := range []string{"", "  ", "a\x00b", string([]byte{0xff}), strings.Repeat("a", 65537)} {
		if validPracticeCode(s) {
			t.Fatal("invalid source accepted")
		}
	}
	if !validPracticeCode("print(42)") || !validPracticeCode(strings.Repeat("a", 65536)) {
		t.Fatal("valid source rejected")
	}
	for _, n := range []int{-1, 0, 6, 100} {
		if (practiceSample{Source: "print(1)", CaseNumber: n}).valid() {
			t.Fatal("invalid sample case")
		}
	}
	if !(practiceSample{Source: "print(1)", CaseNumber: 1}).valid() {
		t.Fatal("valid sample rejected")
	}
}
