package main

import "testing"

func TestCloudTelemetryLabelsAndAuth(t *testing.T) {
	for _, s := range []string{"Authorization=Basic%20MTIzOnNlY3JldA==", "Authorization=Basic MTIzOnNlY3JldA=="} {
		if a, e := cloudAuth(s); e != nil || a != "Basic MTIzOnNlY3JldA==" {
			t.Fatal("valid header rejected")
		}
	}
	for _, s := range []string{"", "Authorization=Basic2lk=", "Authorization=Bearer xyz", "Authorization=Basic%20YWJj", "Authorization=Basic%20MTIzOnNlY3JldA==%0A"} {
		if _, e := cloudAuth(s); e == nil {
			t.Fatal("invalid header accepted")
		}
	}
	if cloudRoute("") != "unmatched" || cloudMethod("secret") != "OTHER" || !cloudHealth("/api/v1/health", 200) || cloudHealth("/api/v1/health", 503) {
		t.Fatal("label or health rule")
	}
	t.Setenv("CODEMENTOR_OTEL_ENABLED", "false")
	if a, e := startCloudTelemetry(t.Context()); a != nil || e != nil {
		t.Fatal("disabled telemetry must not connect")
	}
}
