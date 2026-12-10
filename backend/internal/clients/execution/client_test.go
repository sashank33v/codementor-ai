package execution

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTLSClient(t *testing.T) {
	token := strings.Repeat("ab", 32)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing authentication")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/health":
			w.Write([]byte(`{"service":"codementor-execution","status":"ready"}`))
		case "/execute":
			w.Write([]byte(`{"language":"python","version":"3.12.0","run":{"code":0,"stdout":"42\n","stderr":"","signal":null,"status":null,"wall_time":12,"memory":2048}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	c, err := New(srv.URL, token, ca)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := c.Execute(context.Background(), Request{"python", "print(42)", "", 5000, 256})
	if err != nil || r.Verdict != "success" || r.Stdout != "42\n" || r.RuntimeMS == nil || *r.RuntimeMS != 12 || r.MemoryKB == nil || *r.MemoryKB != 2 {
		t.Fatalf("unexpected result: %+v %v", r, err)
	}
	if _, err = New("http://localhost", token, ca); err == nil {
		t.Fatal("plaintext accepted")
	}
}
func TestFailureClassification(t *testing.T) {
	zero, two := 0, 2
	for _, tc := range []struct {
		status, phase, want string
		code                *int
		err                 bool
	}{
		{"", "run", "success", &zero, false}, {"RE", "run", "runtime_error", &two, false}, {"RE", "compile", "compilation_error", &two, false}, {"TO", "run", "time_limit_exceeded", nil, false}, {"OL", "run", "output_limit_exceeded", nil, false}, {"SG", "run", "runtime_error", nil, false}, {"ML", "run", "memory_limit_exceeded", nil, false}, {"XX", "run", "", nil, true}, {"UNKNOWN", "run", "", nil, true},
	} {
		t.Run(tc.status+tc.phase, func(t *testing.T) {
			got, err := stageVerdict(&stage{Status: &tc.status, Code: tc.code}, tc.phase)
			if got != tc.want || (err != nil) != tc.err {
				t.Fatalf("%s %v", got, err)
			}
		})
	}
}
func TestRejectInvalidRequests(t *testing.T) {
	valid := Request{"go", "package main", "", 5000, 256}
	if Validate(valid) != nil {
		t.Fatal("valid request rejected")
	}
	for _, r := range []Request{{"bash", "x", "", 5000, 256}, {"go", "x", "", 5001, 256}, {"go", "x", "", 5000, -1}, {"go", strings.Repeat("x", 65537), "", 5000, 256}} {
		if !errors.Is(Validate(r), ErrInvalid) {
			t.Fatal("invalid request accepted")
		}
	}
}
func TestGatewayFailures(t *testing.T) {
	for _, status := range []int{429, 503, 302, 200} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "https://example.invalid")
				w.WriteHeader(status)
				if status == 200 {
					w.Write([]byte(strings.Repeat("x", MaxBody+1)))
				}
			}))
			defer srv.Close()
			ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
			c, e := New(srv.URL, strings.Repeat("ab", 32), ca)
			if e != nil {
				t.Fatal(e)
			}
			defer c.Close()
			e = c.Ready(context.Background())
			want := ErrUnavailable
			if status == 429 {
				want = ErrBusy
			}
			if !errors.Is(e, want) {
				t.Fatal(e)
			}
		})
	}
}
