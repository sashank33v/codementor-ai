package main

import (
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestF13MetricsPrivacy(t *testing.T) {
	r := gin.New()
	m := newF13Metrics()
	r.Use(m.middleware)
	r.GET("/users/:id", func(c *gin.Context) { c.Status(200) })
	r.GET("/metrics", m.serve)
	for _, p := range []string{"/users/private-identifier?token=never-record", "/unknown-private-path"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", p, nil))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	s := w.Body.String()
	for _, bad := range []string{"private-identifier", "never-record", "unknown-private-path", "route=\"/metrics\""} {
		if strings.Contains(s, bad) {
			t.Fatalf("unsafe metric label: %s", bad)
		}
	}
	for _, good := range []string{"route=\"/users/:id\"", "route=\"unmatched\"", "codementor_http_request_duration_seconds_bucket", "status=\"404\""} {
		if !strings.Contains(s, good) {
			t.Fatalf("missing %s", good)
		}
	}
}
