package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	otellog "go.opentelemetry.io/otel/log"
	"go.opentelemetry.io/otel/metric"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
)

// Deliberately restrict this opt-in integration to this deployment's Grafana gateway.
const cloudOTLPEndpoint = "https://otlp-gateway-prod-ap-south-1.grafana.net/otlp"

var cloudBuckets = []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 120, 480}

type cloudTelemetry struct {
	mp       *sdkmetric.MeterProvider
	lp       *sdklog.LoggerProvider
	requests metric.Int64Counter
	latency  metric.Float64Histogram
	logger   otellog.Logger
	client   *http.Client
}

func cloudAuth(raw string) (string, error) {
	k, v, ok := strings.Cut(strings.TrimSpace(raw), "=")
	if !ok || !strings.EqualFold(k, "Authorization") {
		return "", errors.New("invalid OTLP authorization")
	}
	auth, e := url.PathUnescape(v)
	if e != nil || !strings.HasPrefix(auth, "Basic ") {
		return "", errors.New("invalid OTLP authorization")
	}
	b, e := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Basic "))
	user, secret, ok := strings.Cut(string(b), ":")
	if e != nil || !ok || user == "" || secret == "" || strings.ContainsAny(auth, "\r\n") {
		return "", errors.New("invalid OTLP authorization")
	}
	return auth, nil
}

func startCloudTelemetry(ctx context.Context) (*cloudTelemetry, error) {
	if os.Getenv("CODEMENTOR_OTEL_ENABLED") != "true" {
		return nil, nil
	}
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != cloudOTLPEndpoint || os.Getenv("OTEL_EXPORTER_OTLP_PROTOCOL") != "http/protobuf" || os.Getenv("OTEL_SERVICE_NAME") != "codementor-backend" {
		return nil, errors.New("invalid cloud telemetry configuration")
	}
	auth, e := cloudAuth(os.Getenv("OTEL_EXPORTER_OTLP_HEADERS"))
	if e != nil {
		return nil, e
	}
	// Never print exporter response bodies or credentials.
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) { log.Print("cloud telemetry export error") }))
	var instance [16]byte
	if _, e = rand.Read(instance[:]); e != nil {
		return nil, errors.New("telemetry instance unavailable")
	}
	res := resource.NewSchemaless(attribute.String("service.name", "codementor-backend"), attribute.String("service.instance.id", hex.EncodeToString(instance[:])), attribute.String("deployment.environment.name", "production"))
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	headers := map[string]string{"Authorization": auth}
	me, e := otlpmetrichttp.New(ctx, otlpmetrichttp.WithEndpointURL(cloudOTLPEndpoint+"/v1/metrics"), otlpmetrichttp.WithHeaders(headers), otlpmetrichttp.WithHTTPClient(client), otlpmetrichttp.WithRetry(otlpmetrichttp.RetryConfig{Enabled: false}))
	if e != nil {
		client.CloseIdleConnections()
		return nil, errors.New("metric exporter initialization failed")
	}
	le, e := otlploghttp.New(ctx, otlploghttp.WithEndpointURL(cloudOTLPEndpoint+"/v1/logs"), otlploghttp.WithHeaders(headers), otlploghttp.WithHTTPClient(client), otlploghttp.WithRetry(otlploghttp.RetryConfig{Enabled: false}))
	if e != nil {
		_ = me.Shutdown(ctx)
		client.CloseIdleConnections()
		return nil, errors.New("log exporter initialization failed")
	}
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithResource(res), sdkmetric.WithReader(sdkmetric.NewPeriodicReader(me, sdkmetric.WithInterval(60*time.Second), sdkmetric.WithTimeout(5*time.Second))), sdkmetric.WithCardinalityLimit(256))
	lp := sdklog.NewLoggerProvider(sdklog.WithResource(res), sdklog.WithProcessor(sdklog.NewBatchProcessor(le, sdklog.WithMaxQueueSize(256), sdklog.WithExportMaxBatchSize(64), sdklog.WithExportInterval(10*time.Second), sdklog.WithExportTimeout(5*time.Second))))
	t := &cloudTelemetry{mp: mp, lp: lp, logger: lp.Logger("codementor.cloud"), client: client}
	m := mp.Meter("codementor.cloud")
	t.requests, e = m.Int64Counter("codementor_http_requests")
	if e != nil {
		t.close()
		return nil, e
	}
	t.latency, e = m.Float64Histogram("codementor_http_duration", metric.WithUnit("s"), metric.WithExplicitBucketBoundaries(cloudBuckets...))
	if e != nil {
		t.close()
		return nil, e
	}
	mem, e := m.Int64ObservableGauge("codementor_process_resident_memory", metric.WithUnit("By"))
	if e != nil {
		t.close()
		return nil, e
	}
	cpu, e := m.Float64ObservableCounter("codementor_process_cpu", metric.WithUnit("s"))
	if e != nil {
		t.close()
		return nil, e
	}
	_, e = m.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		if n, ok := cloudRSS(); ok {
			o.ObserveInt64(mem, n)
		}
		var r syscall.Rusage
		if syscall.Getrusage(syscall.RUSAGE_SELF, &r) == nil {
			o.ObserveFloat64(cpu, float64(r.Utime.Sec+r.Stime.Sec)+float64(r.Utime.Usec+r.Stime.Usec)/1e6)
		}
		return nil
	}, mem, cpu)
	if e != nil {
		t.close()
		return nil, e
	}
	return t, nil
}

func cloudRSS() (int64, bool) {
	b, e := os.ReadFile("/proc/self/status")
	if e != nil {
		return 0, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			f := strings.Fields(line)
			if len(f) == 3 && f[2] == "kB" {
				n, e := strconv.ParseInt(f[1], 10, 64)
				return n * 1024, e == nil && n >= 0
			}
		}
	}
	return 0, false
}
func cloudMethod(s string) string {
	switch s {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return s
	default:
		return "OTHER"
	}
}
func cloudRoute(s string) string {
	if s == "" || len(s) > 160 {
		return "unmatched"
	}
	return s
}
func cloudHealth(route string, status int) bool {
	return status < 400 && (route == "/api/v1/health" || route == "/api/v1/ready" || route == "/health" || route == "/ready" || route == "/readiness")
}
func (t *cloudTelemetry) middleware(c *gin.Context) {
	start := time.Now()
	c.Next()
	route := cloudRoute(c.FullPath())
	status := c.Writer.Status()
	if route == "/metrics" || cloudHealth(route, status) {
		return
	}
	method := cloudMethod(c.Request.Method)
	elapsed := time.Since(start).Seconds()
	ctx := context.Background()
	attrs := metric.WithAttributes(attribute.String("route", route), attribute.String("method", method), attribute.String("status", strconv.Itoa(status)))
	t.requests.Add(ctx, 1, attrs)
	t.latency.Record(ctx, elapsed, attrs)
	var rec otellog.Record
	rec.SetTimestamp(time.Now())
	rec.SetBody(attribute.StringValue("http_request"))
	rec.SetSeverity(otellog.SeverityInfo)
	if status >= 500 {
		rec.SetSeverity(otellog.SeverityError)
	} else if status >= 400 {
		rec.SetSeverity(otellog.SeverityWarn)
	}
	rec.AddAttributes(attribute.String("route", route), attribute.String("method", method), attribute.Int("status", status), attribute.Float64("duration_ms", elapsed*1000))
	t.logger.Emit(ctx, rec)
}
func (t *cloudTelemetry) close() {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	done := make(chan struct{}, 2)
	go func() { _ = t.mp.Shutdown(ctx); done <- struct{}{} }()
	go func() { _ = t.lp.Shutdown(ctx); done <- struct{}{} }()
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-ctx.Done():
			t.client.CloseIdleConnections()
			return
		}
	}
	t.client.CloseIdleConnections()
}
