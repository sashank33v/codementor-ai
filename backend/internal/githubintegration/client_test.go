package githubintegration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testToken = "github_pat_abcdefghijklmnopqrstuvwxyz1234567890"
const baseSHA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
const commitSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
const jobID = "12345678-1234-1234-1234-123456789abc"

type transport func(*http.Request) (*http.Response, error)

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) { return t(r) }
func response(status int, body any) *http.Response {
	b, _ := json.Marshal(body)
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b)))}
}
func fixtureRepo() repository {
	r := repository{ID: 123, Name: "sandbox", Owner: identity{ID: 456, Login: "owner"}, Default: "main"}
	r.Permissions.Push = true
	return r
}
func TestVault(t *testing.T) {
	v, e := newVault(strings.Repeat("a", 64))
	if e != nil {
		t.Fatal(e)
	}
	b, e := v.seal("user", 456, testToken)
	if e != nil || strings.Contains(string(b), testToken) {
		t.Fatal("seal")
	}
	b2, _ := v.seal("user", 456, testToken)
	if string(b) == string(b2) {
		t.Fatal("nonce reuse")
	}
	s, e := v.open("user", 456, b, v.id)
	if e != nil || s != testToken {
		t.Fatal("open")
	}
	for _, u := range []string{"other", ""} {
		if _, e = v.open(u, 456, b, v.id); e == nil {
			t.Fatal("wrong AAD")
		}
	}
	b[len(b)-1] ^= 1
	if _, e = v.open("user", 456, b, v.id); e == nil {
		t.Fatal("tamper accepted")
	}
}
func TestPaths(t *testing.T) {
	for _, p := range []string{"../x.py", "/x.py", "a/.env", "a/.github/x.py", "a/../x.py", "a//b.go", "a\\b.py", "a/%2e.py", "a/secrets.pem"} {
		if validPath(p) {
			t.Fatal(p)
		}
	}
	if !validPath("src/main.go") || !publishPath("codementor/solution.py", "python") || publishPath("src/main.py", "python") || publishPath("codementor/main.go", "python") {
		t.Fatal("path validation")
	}
	if digest("a", "bc") == digest("ab", "c") {
		t.Fatal("ambiguous digest")
	}
}
func TestPublishDraftPR(t *testing.T) {
	r := fixtureRepo()
	n := 0
	steps := []string{"GET /repos/owner/sandbox", "GET /repos/owner/sandbox/branches/main", "GET /repos/owner/sandbox/contents/codementor/demo.py", "POST /repos/owner/sandbox/git/refs", "PUT /repos/owner/sandbox/contents/codementor/demo.py", "POST /repos/owner/sandbox/pulls"}
	g := &ghClient{&http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme != "https" || req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer "+testToken || n >= len(steps) || req.Method+" "+req.URL.Path != steps[n] {
			t.Fatal("unexpected request", req.Method, req.URL.Path, n)
		}
		n++
		var b map[string]any
		if req.Body != nil {
			if json.NewDecoder(req.Body).Decode(&b) != nil {
				t.Fatal("invalid payload")
			}
		}
		switch n {
		case 1:
			return response(200, r), nil
		case 2:
			return response(200, map[string]any{"commit": map[string]string{"sha": baseSHA}}), nil
		case 3:
			return response(404, nil), nil
		case 4:
			if b["ref"] != "refs/heads/codementor/"+jobID || b["sha"] != baseSHA {
				t.Fatal(b)
			}
			return response(201, map[string]any{"ref": b["ref"], "object": map[string]string{"sha": baseSHA}}), nil
		case 5:
			if b["branch"] != "codementor/"+jobID || b["sha"] != nil || b["content"] != "cHJpbnQoMSk=" {
				t.Fatal(b)
			}
			return response(201, map[string]any{"commit": map[string]string{"sha": commitSHA}}), nil
		case 6:
			if b["draft"] != true || b["base"] != "main" || b["head"] != "codementor/"+jobID {
				t.Fatal(b)
			}
			return response(201, map[string]int{"number": 7}), nil
		}
		return nil, errRemote
	})}}
	v, e := g.publish(context.Background(), testToken, r, jobID, baseSHA, "main", "codementor/demo.py", "print(1)", "Add CodeMentor solution")
	if e != nil || v.PR != 7 || v.Commit != commitSHA || n != 6 {
		t.Fatal(v, e, n)
	}
}
func TestPublishRejectStaleBase(t *testing.T) {
	n := 0
	r := fixtureRepo()
	g := &ghClient{&http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		n++
		if req.Method != "GET" {
			t.Fatal("write before preflight")
		}
		if n == 1 {
			return response(200, r), nil
		}
		return response(200, map[string]any{"commit": map[string]string{"sha": commitSHA}}), nil
	})}}
	_, e := g.publish(context.Background(), testToken, r, jobID, baseSHA, "main", "codementor/demo.py", "print(1)", "test")
	if !errors.Is(e, errConflict) || n != 2 {
		t.Fatal(e, n)
	}
}
func TestRemoteErrorsAndFile(t *testing.T) {
	r := fixtureRepo()
	for _, status := range []int{301, 401, 403, 429, 500} {
		g := &ghClient{&http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
			return response(status, map[string]string{"message": testToken}), nil
		})}}
		var out any
		if e := g.call(context.Background(), testToken, "GET", "/user", nil, &out); e == nil || strings.Contains(e.Error(), testToken) {
			t.Fatal(status, e)
		}
	}
	g := &ghClient{&http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		return response(200, map[string]any{"type": "file", "path": "src/demo.py", "sha": baseSHA, "size": 8, "encoding": "base64", "content": "cHJpbnQoMSk="}), nil
	})}}
	_, s, e := g.file(context.Background(), testToken, r, "src/demo.py", baseSHA)
	if e != nil || s != "print(1)" {
		t.Fatal(s, e)
	}
}
