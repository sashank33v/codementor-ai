package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type onlineTransport func(*http.Request) (*http.Response, error)

func (f onlineTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const onlineOK = `{"output":"25\n","error":"","status":"success","exit_code":0,"signal":null,"truncated":false,"time":"0.0248","memory":"8192"}`

func testOnline(t *testing.T, status int, body string) *OnlineCompiler {
	t.Helper()
	c, e := NewOnlineCompiler("test-key")
	if e != nil {
		t.Fatal(e)
	}
	c.http.Transport = onlineTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != onlineEndpoint || r.Method != "POST" || r.Header.Get("Authorization") != "test-key" {
			t.Fatal("unexpected upstream request")
		}
		var b onlineRequest
		if json.NewDecoder(r.Body).Decode(&b) != nil || b.Code != "code" || b.Input != "5\n" || b.TimeLimit != 3 || b.MemoryLimit != 256 {
			t.Fatalf("unexpected payload: %+v", b)
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	return c
}
func onlineTestReq() Request {
	return Request{Language: "python", SourceCode: "code", Stdin: "5\n", TimeoutMS: 3000, MemoryMB: 256}
}
func TestOnlineSuccess(t *testing.T) {
	c := testOnline(t, 200, onlineOK)
	r, e := c.Execute(context.Background(), onlineTestReq())
	if e != nil || r.Verdict != "success" || r.Stdout != "25\n" || r.RuntimeMS == nil || *r.RuntimeMS != 25 || r.MemoryKB == nil || *r.MemoryKB != 8192 || r.Version != "3.14" {
		t.Fatalf("%+v %v", r, e)
	}
}
func TestOnlineMappings(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"output":"","error":"syntax error","status":"error","exit_code":1,"signal":null,"truncated":false}`, "runtime_error"},
		{`{"output":"","error":"","status":"error","exit_code":124,"signal":null,"truncated":false}`, "time_limit_exceeded"},
		{`{"output":"","error":"","status":"error","exit_code":137,"signal":9,"truncated":false}`, "memory_limit_exceeded"},
		{strings.Replace(onlineOK, `"truncated":false`, `"truncated":true`, 1), "output_limit_exceeded"},
		{strings.Replace(onlineOK, `"8192"`, `"300000"`, 1), "memory_limit_exceeded"},
	} {
		c := testOnline(t, 200, tc.body)
		r, e := c.Execute(context.Background(), onlineTestReq())
		if e != nil || r.Verdict != tc.want {
			t.Fatalf("%+v %v want %s", r, e, tc.want)
		}
		if tc.want == "runtime_error" && r.EngineStatus != "onlinecompiler_error_unclassified" {
			t.Fatal("incorrect stage claim")
		}
	}
}
func TestOnlineMalformed(t *testing.T) {
	for _, body := range []string{`{}`, strings.Replace(onlineOK, `"exit_code":0`, `"exit_code":1`, 1), strings.Replace(onlineOK, `"memory":"8192"`, `"memory":"unknown"`, 1)} {
		c := testOnline(t, 200, body)
		if _, e := c.Execute(context.Background(), onlineTestReq()); !errors.Is(e, ErrUnavailable) {
			t.Fatalf("wanted unavailable: %v", e)
		}
	}
}
func TestOnlineHTTPFailures(t *testing.T) {
	for _, s := range []int{302, 401, 429, 500} {
		c := testOnline(t, s, `{}`)
		_, e := c.Execute(context.Background(), onlineTestReq())
		want := ErrUnavailable
		if s == 429 {
			want = ErrBusy
		}
		if !errors.Is(e, want) {
			t.Fatalf("status %d: %v", s, e)
		}
	}
}
func TestOnlineBudgetAndValidation(t *testing.T) {
	c := testOnline(t, 200, onlineOK)
	c.day = time.Now().UTC().Format("2006-01-02")
	c.used = onlineDailyLimit
	r := onlineTestReq()
	if _, e := c.Execute(context.Background(), r); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	r.Language = "unsupported"
	if _, e := c.Execute(context.Background(), r); !errors.Is(e, ErrInvalid) {
		t.Fatal(e)
	}
	if _, e := NewOnlineCompiler("key\nsecret"); e == nil {
		t.Fatal("invalid key accepted")
	}
}
func TestOnlineOutputBound(t *testing.T) {
	s := strings.Repeat("a", 16383) + "😀"
	got, cut := onlineBound(s)
	if !cut || len(got) != 16383 {
		t.Fatal("invalid utf8 bound")
	}
}

func TestOnlineCompilerIDs(t *testing.T) {
	for _, tc := range []struct{ language, id, version string }{{"python", "python-3.14", "3.14"}, {"go", "go-1.26", "1.26"}, {"javascript", "nodejs-24", "24"}} {
		c, e := NewOnlineCompiler("test-key")
		if e != nil {
			t.Fatal(e)
		}
		c.http.Transport = onlineTransport(func(r *http.Request) (*http.Response, error) {
			var q onlineRequest
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.Compiler != tc.id {
				t.Fatalf("expected %s, got %s", tc.id, q.Compiler)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(onlineOK))}, nil
		})
		req := onlineTestReq()
		req.Language = tc.language
		got, e := c.Execute(context.Background(), req)
		if e != nil || got.Language != tc.language || got.Version != tc.version {
			t.Fatalf("%+v %v", got, e)
		}
	}
}
