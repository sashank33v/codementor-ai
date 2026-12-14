package execution

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const MaxBody = 512 * 1024

var ErrUnavailable = errors.New("execution service unavailable")
var ErrBusy = errors.New("execution service busy")
var ErrInvalid = errors.New("invalid execution request")
var tokenPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Request struct {
	Language   string `json:"language"`
	SourceCode string `json:"source_code"`
	Stdin      string `json:"stdin"`
	TimeoutMS  int    `json:"timeout_ms"`
	MemoryMB   int    `json:"memory_mb"`
}

func Validate(r Request) error {
	switch r.Language {
	case "python", "go", "javascript":
	default:
		return ErrInvalid
	}
	if strings.TrimSpace(r.SourceCode) == "" || len(r.SourceCode) > 65536 || len(r.Stdin) > 16384 || !utf8.ValidString(r.SourceCode) || !utf8.ValidString(r.Stdin) || strings.ContainsRune(r.SourceCode, 0) || strings.ContainsRune(r.Stdin, 0) || r.TimeoutMS < 100 || r.TimeoutMS > 5000 || r.MemoryMB < 16 || r.MemoryMB > 256 {
		return ErrInvalid
	}
	return nil
}

type Result struct {
	Language     string  `json:"language"`
	Version      string  `json:"version"`
	Verdict      string  `json:"verdict"`
	Stdout       string  `json:"stdout"`
	Stderr       string  `json:"stderr"`
	ExitCode     *int    `json:"exit_code"`
	Signal       *string `json:"signal"`
	RuntimeMS    *int64  `json:"runtime_ms"`
	MemoryKB     *int64  `json:"memory_kb"`
	EngineStatus string  `json:"engine_status,omitempty"`
	Stage        string  `json:"stage"`
}
type stage struct {
	Stdout   string  `json:"stdout"`
	Stderr   string  `json:"stderr"`
	Code     *int    `json:"code"`
	Signal   *string `json:"signal"`
	Status   *string `json:"status"`
	WallTime *int64  `json:"wall_time"`
	Memory   *int64  `json:"memory"`
}
type rawResult struct {
	Language string `json:"language"`
	Version  string `json:"version"`
	Compile  *stage `json:"compile"`
	Run      *stage `json:"run"`
}

func stageVerdict(s *stage, phase string) (string, error) {
	if s == nil {
		return "", ErrUnavailable
	}
	status := ""
	if s.Status != nil {
		status = *s.Status
	}
	switch status {
	case "TO":
		return "time_limit_exceeded", nil
	case "OL", "EL":
		return "output_limit_exceeded", nil
	case "ML":
		return "memory_limit_exceeded", nil // only explicit engine classification
	case "XX":
		return "", ErrUnavailable
	case "", "OK", "RE", "SG":
	default:
		return "", ErrUnavailable
	}
	if (status == "" || status == "OK") && s.Code != nil && *s.Code == 0 && s.Signal == nil {
		return "success", nil
	}
	if s.Code == nil && s.Signal == nil && status == "" {
		return "", ErrUnavailable
	}
	if phase == "compile" {
		return "compilation_error", nil
	}
	return "runtime_error", nil
}
func normalize(raw rawResult, language string) (Result, error) {
	versions := map[string]map[string]bool{
		"python": {"3.12.0": true, "3.12.16": true},
		"go": {"1.16.2": true, "1.27.5": true},
		"javascript": {"20.11.1": true, "24.24.0": true},
	}
	if raw.Language != language || !versions[language][raw.Version] {
		return Result{}, ErrUnavailable
	}
	s, phase := raw.Run, "run"
	if raw.Compile != nil {
		v, err := stageVerdict(raw.Compile, "compile")
		if err != nil {
			return Result{}, err
		}
		if v != "success" {
			s, phase = raw.Compile, "compile"
		}
	}
	v, err := stageVerdict(s, phase)
	if err != nil {
		return Result{}, err
	}
	if len(s.Stdout) > 16384 || len(s.Stderr) > 16384 {
		return Result{}, ErrUnavailable
	}
	result := Result{Language: language, Version: raw.Version, Verdict: v, Stdout: s.Stdout, Stderr: s.Stderr, ExitCode: s.Code, Signal: s.Signal, Stage: phase}
	if s.Status != nil {
		result.EngineStatus = *s.Status
	}
	if s.WallTime != nil && *s.WallTime >= 0 {
		result.RuntimeMS = s.WallTime
	}
	if s.Memory != nil && *s.Memory >= 0 {
		kb := *s.Memory / 1024
		if *s.Memory%1024 != 0 {
			kb++
		}
		result.MemoryKB = &kb
	}
	return result, nil
}

type Client struct {
	base, token string
	http        *http.Client
}

func New(base, token, caB64 string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || !tokenPattern.MatchString(token) {
		return nil, errors.New("invalid execution gateway configuration")
	}
	pem, err := base64.StdEncoding.DecodeString(caB64)
	if err != nil || len(pem) > 65536 {
		return nil, errors.New("invalid execution CA")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("invalid execution CA")
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	tr.MaxConnsPerHost = 4
	tr.ResponseHeaderTimeout = 45 * time.Second
	return &Client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Transport: tr, Timeout: 50 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (c *Client) Close() { c.http.CloseIdleConnections() }
func (c *Client) call(ctx context.Context, method, path string, data any, out any) error {
	var body io.Reader
	if data != nil {
		b, e := json.Marshal(data)
		if e != nil || len(b) > MaxBody {
			return ErrInvalid
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if e != nil {
		return ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	res, e := c.http.Do(req)
	if e != nil {
		return ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 429 {
		return ErrBusy
	}
	if res.StatusCode != 200 {
		return ErrUnavailable
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, MaxBody+1))
	if e != nil || len(b) > MaxBody || json.Unmarshal(b, out) != nil {
		return ErrUnavailable
	}
	return nil
}
func (c *Client) Ready(ctx context.Context) error {
	var response struct {
		Service string `json:"service"`
		Status  string `json:"status"`
	}
	if e := c.call(ctx, "GET", "/health", nil, &response); e != nil {
		return e
	}
	if response.Service != "codementor-execution" || response.Status != "ready" {
		return ErrUnavailable
	}
	return nil
}
func (c *Client) Execute(ctx context.Context, r Request) (Result, error) {
	if e := Validate(r); e != nil {
		return Result{}, e
	}
	var raw rawResult
	if e := c.call(ctx, "POST", "/execute", r, &raw); e != nil {
		return Result{}, e
	}
	return normalize(raw, r.Language)
}
