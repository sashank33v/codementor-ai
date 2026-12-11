package githubintegration

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	errInvalid  = errors.New("invalid GitHub request")
	errConflict = errors.New("GitHub state conflict")
	errStrict   = errors.New("GitHub disabled during strict practice")
	errDisabled = errors.New("GitHub integration disabled")
	errRemote   = errors.New("GitHub request failed")
	errMissing  = errors.New("GitHub resource unavailable")
	errRate     = errors.New("GitHub capacity or rate limit reached")
	uuidRE      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	shaRE       = regexp.MustCompile(`^[a-f0-9]{40}$`)
	slugRE      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,199}$`)
	pathPart    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,149}$`)
	tokenRE     = regexp.MustCompile(`^github_pat_[A-Za-z0-9_]{20,240}$`)
)

type vault struct {
	aead cipher.AEAD
	id   string
}

func newVault(key string) (*vault, error) {
	b, e := hex.DecodeString(key)
	if e != nil || len(b) != 32 {
		return nil, errInvalid
	}
	block, e := aes.NewCipher(b)
	if e != nil {
		return nil, e
	}
	a, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	h := sha256.Sum256(b)
	return &vault{a, hex.EncodeToString(h[:8])}, nil
}
func (v *vault) seal(user string, githubID int64, token string) ([]byte, error) {
	n := make([]byte, v.aead.NonceSize())
	if _, e := rand.Read(n); e != nil {
		return nil, e
	}
	return v.aead.Seal(n, n, []byte(token), []byte(fmt.Sprintf("f11:%s:%d", user, githubID))), nil
}
func (v *vault) open(user string, githubID int64, data []byte, id string) (string, error) {
	n := v.aead.NonceSize()
	if id != v.id || len(data) < n+v.aead.Overhead() {
		return "", errConflict
	}
	b, e := v.aead.Open(nil, data[:n], data[n:], []byte(fmt.Sprintf("f11:%s:%d", user, githubID)))
	if e != nil || !tokenRE.Match(b) {
		return "", errConflict
	}
	return string(b), nil
}
func validPath(p string) bool {
	if len(p) > 350 || p == "" || path.Clean(p) != p {
		return false
	}
	for _, v := range strings.Split(p, "/") {
		if !pathPart.MatchString(v) || strings.Contains(v, "..") || strings.HasPrefix(v, ".") {
			return false
		}
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".go", ".py", ".js", ".ts", ".java", ".c", ".cpp", ".cs", ".rs", ".rb", ".php", ".kt", ".swift", ".sh", ".sql", ".md", ".txt":
		return true
	}
	return false
}
func publishPath(p, lang string) bool {
	if !validPath(p) || !strings.HasPrefix(p, "codementor/") {
		return false
	}
	return map[string]string{"python": ".py", "go": ".go", "javascript": ".js"}[lang] == path.Ext(p)
}
func escapedPath(p string) string {
	a := strings.Split(p, "/")
	for i := range a {
		a[i] = url.PathEscape(a[i])
	}
	return strings.Join(a, "/")
}
func digest(parts ...string) string {
	b, _ := json.Marshal(parts)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type ghClient struct{ http *http.Client }

func newClient() *ghClient {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &ghClient{&http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Fixed HTTPS origin; never follow user-supplied URLs or redirects, never log credentials/body.
func (g *ghClient) call(ctx context.Context, token, method, endpoint string, in, out any) error {
	if !strings.HasPrefix(endpoint, "/") || strings.HasPrefix(endpoint, "//") {
		return errInvalid
	}
	var body io.Reader
	if in != nil {
		b, e := json.Marshal(in)
		if e != nil {
			return errInvalid
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, "https://api.github.com"+endpoint, body)
	if e != nil {
		return errInvalid
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "CodeMentorAI-F11")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	r, e := g.http.Do(req)
	if e != nil {
		return errRemote
	}
	defer r.Body.Close()
	switch r.StatusCode {
	case 200, 201:
	case 404:
		return errMissing
	case 429:
		return errRate
	case 403:
		if r.Header.Get("X-RateLimit-Remaining") == "0" || r.Header.Get("Retry-After") != "" {
			return errRate
		}
		return errRemote
	default:
		return errRemote
	}
	b, e := io.ReadAll(io.LimitReader(r.Body, 2<<20+1))
	if e != nil || len(b) > 2<<20 || json.Unmarshal(b, out) != nil {
		return errRemote
	}
	return nil
}

type identity struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}
type repository struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Owner       identity `json:"owner"`
	Default     string   `json:"default_branch"`
	Private     bool     `json:"private"`
	Archived    bool     `json:"archived"`
	Fork        bool     `json:"fork"`
	Language    string   `json:"language"`
	Permissions struct {
		Push bool `json:"push"`
	} `json:"permissions"`
}

func (r repository) valid() bool {
	return r.ID > 0 && slugRE.MatchString(r.Owner.Login) && slugRE.MatchString(r.Name) && r.Default != "" && len(r.Default) <= 255 && !strings.ContainsAny(r.Default, "\x00\r\n")
}
func (r repository) endpoint() string {
	return "/repos/" + url.PathEscape(r.Owner.Login) + "/" + url.PathEscape(r.Name)
}
func (r repository) web() string { return "https://github.com/" + r.Owner.Login + "/" + r.Name }
func (g *ghClient) repo(ctx context.Context, t string, r repository) (repository, error) {
	var actual repository
	if !r.valid() {
		return actual, errInvalid
	}
	e := g.call(ctx, t, "GET", r.endpoint(), nil, &actual)
	if e != nil {
		return actual, e
	}
	if !actual.valid() || actual.ID != r.ID {
		return actual, errConflict
	}
	return actual, nil
}
func (g *ghClient) head(ctx context.Context, t string, r repository) (string, error) {
	var v struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	e := g.call(ctx, t, "GET", r.endpoint()+"/branches/"+url.PathEscape(r.Default), nil, &v)
	if e != nil {
		return "", e
	}
	if !shaRE.MatchString(v.Commit.SHA) {
		return "", errRemote
	}
	return v.Commit.SHA, nil
}

type remoteFile struct {
	Type      string `json:"type"`
	Path      string `json:"path"`
	SHA       string `json:"sha"`
	Encoding  string `json:"encoding"`
	Content   string `json:"content"`
	Size      int    `json:"size"`
	Target    string `json:"target"`
	Submodule string `json:"submodule_git_url"`
}

func (g *ghClient) file(ctx context.Context, t string, r repository, p, ref string) (remoteFile, string, error) {
	var f remoteFile
	if !validPath(p) || !shaRE.MatchString(ref) {
		return f, "", errInvalid
	}
	e := g.call(ctx, t, "GET", r.endpoint()+"/contents/"+escapedPath(p)+"?ref="+ref, nil, &f)
	if e != nil {
		return f, "", e
	}
	if f.Type != "file" || f.Path != p || f.Encoding != "base64" || f.Size < 0 || f.Size > 65536 || !shaRE.MatchString(f.SHA) || f.Target != "" || f.Submodule != "" {
		return f, "", errInvalid
	}
	b, e := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
	if e != nil || len(b) != f.Size || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return f, "", errInvalid
	}
	return f, string(b), nil
}

type publishResult struct {
	Stage  string `json:"stage"`
	Commit string `json:"commit_sha,omitempty"`
	PR     int    `json:"pull_request_number,omitempty"`
	URL    string `json:"pull_request_url,omitempty"`
}

// One attempt only. A failed/ambiguous external write is not retried automatically.
func (g *ghClient) publish(ctx context.Context, t string, r repository, id, base, baseBranch, p, content, message string) (publishResult, error) {
	v := publishResult{Stage: "preflight"}
	actual, e := g.repo(ctx, t, r)
	if e != nil {
		return v, e
	}
	if actual.Archived || !actual.Permissions.Push || actual.Default != baseBranch || !uuidRE.MatchString(id) || !shaRE.MatchString(base) || !validPath(p) || !strings.HasPrefix(p, "codementor/") {
		return v, errConflict
	}
	head, e := g.head(ctx, t, actual)
	if e != nil {
		return v, e
	}
	if head != base {
		return v, errConflict
	}
	_, _, e = g.file(ctx, t, actual, p, base)
	if !errors.Is(e, errMissing) {
		if e != nil {
			return v, e
		}
		return v, errConflict
	}
	branch := "codementor/" + id
	v.Stage = "create_branch"
	var ref struct {
		Ref    string `json:"ref"`
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	e = g.call(ctx, t, "POST", actual.endpoint()+"/git/refs", map[string]string{"ref": "refs/heads/" + branch, "sha": base}, &ref)
	if e != nil {
		return v, e
	}
	if ref.Ref != "refs/heads/"+branch || ref.Object.SHA != base {
		return v, errRemote
	}
	v.Stage = "create_commit"
	var commit struct {
		Commit struct {
			SHA string `json:"sha"`
		} `json:"commit"`
	}
	e = g.call(ctx, t, "PUT", actual.endpoint()+"/contents/"+escapedPath(p), map[string]string{"branch": branch, "message": message, "content": base64.StdEncoding.EncodeToString([]byte(content))}, &commit)
	if e != nil {
		return v, e
	}
	if !shaRE.MatchString(commit.Commit.SHA) {
		return v, errRemote
	}
	v.Commit = commit.Commit.SHA
	v.Stage = "create_pull_request"
	var pr struct {
		Number int `json:"number"`
	}
	e = g.call(ctx, t, "POST", actual.endpoint()+"/pulls", map[string]any{"title": message, "head": branch, "base": baseBranch, "body": "User-approved CodeMentor AI export. Review the changes and test before merging.", "draft": true}, &pr)
	if e != nil {
		return v, e
	}
	if pr.Number < 1 {
		return v, errRemote
	}
	v.PR = pr.Number
	v.URL = fmt.Sprintf("%s/pull/%d", actual.web(), pr.Number)
	v.Stage = "completed"
	return v, nil
}
