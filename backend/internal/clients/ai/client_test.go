package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const healthyResponse = `{
	"status": "healthy",
	"service": "codementor-ai-service",
	"version": "0.1.0",
	"timestamp": "2026-12-09T10:00:00Z"
}`

func TestInvalidBaseURL(t *testing.T) {

	invalidURLs := []string{
		"",
		"invalid-url",
		"ftp://localhost",
		"http://",
		"http://user:password@localhost",
		"http://localhost?token=secret",
		"http://localhost/unexpected",
	}

	for _, address := range invalidURLs {

		client, err := New(address)

		if err == nil {
			client.Close()
			t.Error("expected invalid URL rejection")
		}
	}
}

func TestHealthResponses(t *testing.T) {

	tests := []struct {
		name      string
		status    int
		body      string
		wantError bool
	}{
		{
			name:   "HealthyService",
			status: http.StatusOK,
			body:   healthyResponse,
		},
		{
			name:      "ServiceUnavailable",
			status:    http.StatusServiceUnavailable,
			body:      `{"status":"unavailable"}`,
			wantError: true,
		},
		{
			name:      "InvalidJSON",
			status:    http.StatusOK,
			body:      "invalid-json",
			wantError: true,
		},
		{
			name:   "UnhealthyService",
			status: http.StatusOK,
			body: `{
				"status":"unhealthy",
				"service":"codementor-ai-service"
			}`,
			wantError: true,
		},
		{
			name:   "UnexpectedService",
			status: http.StatusOK,
			body: `{
				"status":"healthy",
				"service":"another-service"
			}`,
			wantError: true,
		},
		{
			name:      "OversizedResponse",
			status:    http.StatusOK,
			body:      strings.Repeat("a", 70*1024),
			wantError: true,
		},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			server := httptest.NewServer(
				http.HandlerFunc(
					func(w http.ResponseWriter, r *http.Request) {

						if r.Method != http.MethodGet ||
							r.URL.Path != "/health" {

							t.Error("unexpected HTTP request")
						}

						w.Header().Set(
							"Content-Type",
							"application/json",
						)

						w.WriteHeader(tt.status)

						_, _ = w.Write([]byte(tt.body))
					},
				),
			)

			defer server.Close()

			client, err := New(server.URL)

			if err != nil {
				t.Fatal(err)
			}

			defer client.Close()

			response, err := client.Health(
				context.Background(),
			)

			if tt.wantError {
				if err == nil {
					t.Fatal("expected an error")
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if response.Service != "codementor-ai-service" {
				t.Fatal("unexpected service identity")
			}
		})
	}
}

func TestHealthContextTimeout(t *testing.T) {

	server := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
			},
		),
	)

	defer server.Close()

	client, err := New(server.URL)

	if err != nil {
		t.Fatal(err)
	}

	defer client.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)

	defer cancel()

	if err := client.Ping(ctx); err == nil {
		t.Fatal("expected timeout error")
	}
}

func TestHealthConnectionFailure(t *testing.T) {

	server := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			},
		),
	)

	address := server.URL

	server.Close()

	client, err := New(address)

	if err != nil {
		t.Fatal(err)
	}

	defer client.Close()

	if err := client.Ping(context.Background()); err == nil {
		t.Fatal("expected connection failure")
	}
}

func TestHealthRejectsRedirect(t *testing.T) {

	server := httptest.NewServer(
		http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {

				if r.URL.Path == "/health" {
					http.Redirect(
						w,
						r,
						"/redirected",
						http.StatusFound,
					)
					return
				}

				t.Error("client followed unexpected redirect")
			},
		),
	)

	defer server.Close()

	client, err := New(server.URL)

	if err != nil {
		t.Fatal(err)
	}

	defer client.Close()

	if err := client.Ping(context.Background()); err == nil {
		t.Fatal("expected redirect rejection")
	}
}
