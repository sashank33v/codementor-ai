package progress

import (
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"regexp"
	"strconv"
)

var ErrInvalid = errors.New("invalid progress filter or mistake state")
var ErrStrict = errors.New("progress disabled during strict practice")

type Filter struct {
	Days     int
	Language string
}

func supported(s string) bool { return s == "python" || s == "go" || s == "javascript" }
func ParseFilter(raw string) (Filter, error) {
	f := Filter{30, "all"}
	if len(raw) > 256 {
		return Filter{}, ErrInvalid
	}
	q, e := url.ParseQuery(raw)
	if e != nil {
		return Filter{}, ErrInvalid
	}
	for k, v := range q {
		if len(v) != 1 {
			return Filter{}, ErrInvalid
		}
		switch k {
		case "days":
			n, e := strconv.Atoi(v[0])
			if e != nil || strconv.Itoa(n) != v[0] || (n != 7 && n != 30 && n != 90) {
				return Filter{}, ErrInvalid
			}
			f.Days = n
		case "language":
			if v[0] != "all" && !supported(v[0]) {
				return Filter{}, ErrInvalid
			}
			f.Language = v[0]
		default:
			return Filter{}, ErrInvalid
		}
	}
	return f, nil
}

type StateRequest struct {
	Language string `json:"language"`
	Topic    string `json:"topic"`
	Verdict  string `json:"verdict"`
	Status   string `json:"status"`
}

var topicPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,99}$`)

func (r StateRequest) Validate() error {
	if !supported(r.Language) || !topicPattern.MatchString(r.Topic) {
		return ErrInvalid
	}
	switch r.Verdict {
	case "wrong_answer", "compilation_error", "runtime_error", "time_limit_exceeded", "memory_limit_exceeded":
	default:
		return ErrInvalid
	}
	switch r.Status {
	case "active", "improving", "resolved":
	default:
		return ErrInvalid
	}
	return nil
}

// Reject unknown fields, duplicate keys, non-string values and trailing JSON.
func decodeState(r io.Reader) (StateRequest, error) {
	var out StateRequest
	d := json.NewDecoder(r)
	t, e := d.Token()
	if e != nil || t != json.Delim('{') {
		return out, ErrInvalid
	}
	seen := map[string]bool{}
	for d.More() {
		k, e := d.Token()
		key, ok := k.(string)
		if e != nil || !ok || seen[key] {
			return out, ErrInvalid
		}
		seen[key] = true
		var value *string
		if e = d.Decode(&value); e != nil || value == nil {
			return out, ErrInvalid
		}
		switch key {
		case "language":
			out.Language = *value
		case "topic":
			out.Topic = *value
		case "verdict":
			out.Verdict = *value
		case "status":
			out.Status = *value
		default:
			return out, ErrInvalid
		}
	}
	t, e = d.Token()
	if e != nil || t != json.Delim('}') || d.Decode(new(any)) != io.EOF {
		return out, ErrInvalid
	}
	return out, out.Validate()
}
