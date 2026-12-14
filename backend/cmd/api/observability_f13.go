package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Staging-only instrumentation. Route templates, not raw URLs, keep cardinality bounded.
var f13Buckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 480}

type f13Key struct{ Method, Route, Status string }
type f13Sample struct {
	Count   uint64
	Sum     float64
	Buckets [15]uint64
}
type f13Metrics struct {
	mu   sync.Mutex
	rows map[f13Key]f13Sample
}

func newF13Metrics() *f13Metrics { return &f13Metrics{rows: make(map[f13Key]f13Sample)} }
func (m *f13Metrics) middleware(c *gin.Context) {
	start := time.Now()
	c.Next()
	if c.FullPath() == "/metrics" {
		return
	}
	route := c.FullPath()
	if route == "" {
		route = "unmatched"
	}
	method := c.Request.Method
	switch method {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD":
	default:
		method = "OTHER"
	}
	status := strconv.Itoa(c.Writer.Status())
	elapsed := time.Since(start).Seconds()
	key := f13Key{method, route, status}
	m.mu.Lock()
	s := m.rows[key]
	s.Count++
	s.Sum += elapsed
	for i, b := range f13Buckets {
		if elapsed <= b {
			s.Buckets[i]++
		}
	}
	m.rows[key] = s
	m.mu.Unlock()
	// Never record user identity, headers, request body, raw path or query string.
	row, _ := json.Marshal(map[string]any{"event": "f13_http", "method": method, "route": route, "status": c.Writer.Status(), "duration_ms": elapsed * 1000})
	fmt.Fprintln(os.Stdout, string(row))
}
func (m *f13Metrics) serve(c *gin.Context) {
	m.mu.Lock()
	rows := make(map[f13Key]f13Sample, len(m.rows))
	for k, v := range m.rows {
		rows[k] = v
	}
	m.mu.Unlock()
	keys := make([]f13Key, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.Method != b.Method {
			return a.Method < b.Method
		}
		if a.Route != b.Route {
			return a.Route < b.Route
		}
		return a.Status < b.Status
	})
	c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	fmt.Fprintln(c.Writer, "# HELP codementor_http_requests_total HTTP requests completed.\n# TYPE codementor_http_requests_total counter")
	for _, k := range keys {
		v := rows[k]
		labels := fmt.Sprintf("method=%q,route=%q,status=%q", k.Method, k.Route, k.Status)
		fmt.Fprintf(c.Writer, "codementor_http_requests_total{%s} %d\n", labels, v.Count)
	}
	fmt.Fprintln(c.Writer, "# HELP codementor_http_request_duration_seconds HTTP request duration in seconds.\n# TYPE codementor_http_request_duration_seconds histogram")
	for _, k := range keys {
		v := rows[k]
		labels := fmt.Sprintf("method=%q,route=%q,status=%q", k.Method, k.Route, k.Status)
		for i, b := range f13Buckets {
			fmt.Fprintf(c.Writer, "codementor_http_request_duration_seconds_bucket{%s,le=%q} %d\n", labels, strconv.FormatFloat(b, 'g', -1, 64), v.Buckets[i])
		}
		fmt.Fprintf(c.Writer, "codementor_http_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\ncodementor_http_request_duration_seconds_sum{%s} %g\ncodementor_http_request_duration_seconds_count{%s} %d\n", labels, v.Count, labels, v.Sum, labels, v.Count)
	}
}
