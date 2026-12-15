package execution

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var errPracticeConflict = errors.New("practice conflict")
var errPracticeBudget = errors.New("practice budget exceeded")
var errPracticeInvalid = errors.New("invalid practice configuration")

type practiceStart struct {
	QuestionID      string `json:"question_id"`
	Mode            string `json:"mode"`
	DurationMinutes int    `json:"duration_minutes,omitempty"`
}

func (r practiceStart) valid() bool {
	if !uuidPattern.MatchString(r.QuestionID) {
		return false
	}
	switch r.Mode {
	case "guided":
		return r.DurationMinutes == 0
	case "strict":
		return r.DurationMinutes >= 5 && r.DurationMinutes <= 120
	default:
		return false
	}
}

type practiceCode struct {
	Source       string `json:"source_code"`
	CloudConsent bool   `json:"cloud_execution_consent,omitempty"`
}

func validPracticeCode(s string) bool {
	return strings.TrimSpace(s) != "" && len(s) <= 65536 && utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

type practiceSample struct {
	Source       string `json:"source_code"`
	CaseNumber   int    `json:"case_number"`
	CloudConsent bool   `json:"cloud_execution_consent,omitempty"`
}

func (s practiceSample) valid() bool {
	return validPracticeCode(s.Source) && s.CaseNumber >= 1 && s.CaseNumber <= MaxCases
}
