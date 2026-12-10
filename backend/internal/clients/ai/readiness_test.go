package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadyPing(t *testing.T) {

	tests := []struct {
		name      string
		status    int
		body      string
		wantError bool
	}{
		{
			name:   "Ready",
			status: http.StatusOK,
			body: `{
				"status":"ready",
				"service":"codementor-ai-service",
				"dependencies":{
					"postgresql":{"status":"up"}
				}
			}`,
		},
		{
			name:      "Unavailable",
			status:    http.StatusServiceUnavailable,
			body:      `{"status":"not_ready"}`,
			wantError: true,
		},
		{
			name:   "UnexpectedService",
			status: http.StatusOK,
			body: `{
				"status":"ready",
				"service":"unknown-service",
				"dependencies":{
					"postgresql":{"status":"up"}
				}
			}`,
			wantError: true,
		},
		{
			name:   "DatabaseDown",
			status: http.StatusOK,
			body: `{
				"status":"ready",
				"service":"codementor-ai-service",
				"dependencies":{
					"postgresql":{"status":"down"}
				}
			}`,
			wantError: true,
		},
		{
			name:   "MissingDependency",
			status: http.StatusOK,
			body: `{
				"status":"ready",
				"service":"codementor-ai-service"
			}`,
			wantError: true,
		},
		{
			name:   "InvalidReadinessStatus",
			status: http.StatusOK,
			body: `{
				"status":"not_ready",
				"service":"codementor-ai-service",
				"dependencies":{
					"postgresql":{"status":"up"}
				}
			}`,
			wantError: true,
		},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			server := httptest.NewServer(
				http.HandlerFunc(
					func(w http.ResponseWriter, r *http.Request) {

						if r.Method != http.MethodGet ||
							r.URL.Path != "/ready" {

							t.Error("unexpected readiness request")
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

			err = client.ReadyPing(context.Background())

			if (err != nil) != tt.wantError {
				t.Fatalf(
					"unexpected readiness result: %v",
					err,
				)
			}
		})
	}
}
