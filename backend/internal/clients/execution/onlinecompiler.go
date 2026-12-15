package execution

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// OnlineCompiler is an opt-in external playground client, not a trusted grading runner.
const onlineEndpoint = "https://api.onlinecompiler.io/api/run-code-sync/"
const onlineDailyLimit = 100 // process-local secondary guard; configure a persistent per-key cap at the provider.
const onlineOutputLimit = 16384

type OnlineCompiler struct {
	key   string
	http  *http.Client
	mu    sync.Mutex
	day   string
	used  int
	slots chan struct{}
}

type onlineRequest struct {
	Compiler    string  `json:"compiler"`
	Code        string  `json:"code"`
	Input       string  `json:"input"`
	TimeLimit   float64 `json:"time_limit"`
	MemoryLimit int     `json:"memory_limit"`
}
type onlineResponse struct {
	Output    *string         `json:"output"`
	Error     *string         `json:"error"`
	Status    string          `json:"status"`
	ExitCode  *int            `json:"exit_code"`
	Signal    *int            `json:"signal"`
	Truncated *bool           `json:"truncated"`
	Time      json.RawMessage `json:"time"`
	Memory    json.RawMessage `json:"memory"`
}

func NewOnlineCompiler(key string) (*OnlineCompiler, error) {
	if len(key) == 0 || len(key) > 512 {
		return nil, errors.New("invalid OnlineCompiler key")
	}
	for _, ch := range key {
		if ch < 33 || ch > 126 {
			return nil, errors.New("invalid OnlineCompiler key")
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	tr.MaxConnsPerHost = 2
	tr.ResponseHeaderTimeout = 40 * time.Second
	return &OnlineCompiler{key: key, slots: make(chan struct{}, 2), http: &http.Client{Transport: tr, Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *OnlineCompiler) Close() { c.http.CloseIdleConnections() }

// CheckLearningBudget is a local admission check, not an upstream health probe
// or a reservation. Concurrent calls may still consume capacity.
func (c *OnlineCompiler) CheckLearningBudget(n int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	used := c.used
	if c.day != time.Now().UTC().Format("2006-01-02") {
		used = 0
	}
	if n < 1 || n > onlineDailyLimit-used || len(c.slots) >= cap(c.slots) {
		return ErrBusy
	}
	return nil
}
func (c *OnlineCompiler) reserve() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	day := time.Now().UTC().Format("2006-01-02")
	if c.day != day {
		c.day = day
		c.used = 0
	}
	if c.used >= onlineDailyLimit {
		return false
	}
	c.used++
	return true
}
func onlineMetric(raw json.RawMessage, scale float64, integral bool) *int64 {
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var s string
	if raw[0] == '"' {
		if json.Unmarshal(raw, &s) != nil {
			return nil
		}
	} else {
		s = string(raw)
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n*scale > 1e12 || (integral && n != math.Trunc(n)) {
		return nil
	}
	v := int64(math.Round(n * scale))
	return &v
}
func onlineBound(s string) (string, bool) {
	if len(s) <= onlineOutputLimit {
		return s, false
	}
	s = s[:onlineOutputLimit]
	for !utf8.ValidString(s) && len(s) > 0 {
		s = s[:len(s)-1]
	}
	return s, true
}
func normalizeOnline(raw onlineResponse, r Request, version string) (Result, error) {
	if raw.Output == nil || raw.Error == nil || raw.ExitCode == nil || raw.Truncated == nil || (raw.Status != "success" && raw.Status != "error") || *raw.ExitCode < 0 || *raw.ExitCode > 255 {
		return Result{}, ErrUnavailable
	}
	if (raw.Status == "success") != (*raw.ExitCode == 0) || (*raw.ExitCode == 0 && raw.Signal != nil) {
		return Result{}, ErrUnavailable
	}
	stdout, ot := onlineBound(*raw.Output)
	stderr, et := onlineBound(*raw.Error)
	result := Result{Language: r.Language, Version: version, Verdict: "success", Stage: "run", Stdout: stdout, Stderr: stderr, ExitCode: raw.ExitCode, RuntimeMS: onlineMetric(raw.Time, 1000, false), MemoryKB: onlineMetric(raw.Memory, 1, true), EngineStatus: "onlinecompiler"}
	if raw.Signal != nil {
		if *raw.Signal < 1 || *raw.Signal > 127 {
			return Result{}, ErrUnavailable
		}
		s := strconv.Itoa(*raw.Signal)
		result.Signal = &s
	}
	switch {
	case *raw.ExitCode == 124:
		result.Verdict = "time_limit_exceeded"
	case *raw.ExitCode == 137 && raw.Signal != nil && *raw.Signal == 9:
		result.Verdict = "memory_limit_exceeded"
	case *raw.Truncated || ot || et || (*raw.ExitCode == 153 && raw.Signal != nil && *raw.Signal == 25):
		result.Verdict = "output_limit_exceeded"
	case *raw.ExitCode != 0:
		result.Verdict = "runtime_error"
		result.EngineStatus = "onlinecompiler_error_unclassified"
	case result.MemoryKB != nil && *result.MemoryKB > int64(r.MemoryMB)*1024:
		result.Verdict = "memory_limit_exceeded"
	}
	// A successful status requires usable memory evidence to enforce the requested post-run limit.
	if result.Verdict == "success" && result.MemoryKB == nil {
		return Result{}, ErrUnavailable
	}
	return result, nil
}
func (c *OnlineCompiler) Execute(ctx context.Context, r Request) (Result, error) {
	if Validate(r) != nil {
		return Result{}, ErrInvalid
	}
	var compiler, version string
	switch r.Language {
	case "python":
		compiler, version = "python-3.14", "3.14"
	case "go":
		compiler, version = "go-1.26", "1.26"
	case "javascript":
		compiler, version = "nodejs-24", "24"
	default:
		return Result{}, ErrInvalid
	}
	if ctx.Err() != nil {
		return Result{}, ErrUnavailable
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	default:
		return Result{}, ErrBusy
	}
	if !c.reserve() {
		return Result{}, ErrBusy
	}
	b, err := json.Marshal(onlineRequest{Compiler: compiler, Code: r.SourceCode, Input: r.Stdin, TimeLimit: float64(r.TimeoutMS) / 1000, MemoryLimit: r.MemoryMB})
	if err != nil {
		return Result{}, ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, onlineEndpoint, bytes.NewReader(b))
	if err != nil {
		return Result{}, ErrUnavailable
	}
	req.Header.Set("Authorization", c.key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return Result{}, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return Result{}, ErrBusy
	}
	if res.StatusCode != 200 || !strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "application/json") {
		return Result{}, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, MaxBody+1))
	if err != nil || len(data) > MaxBody {
		return Result{}, ErrUnavailable
	}
	var raw onlineResponse
	if json.Unmarshal(data, &raw) != nil {
		return Result{}, ErrUnavailable
	}
	return normalizeOnline(raw, r, version)
}
