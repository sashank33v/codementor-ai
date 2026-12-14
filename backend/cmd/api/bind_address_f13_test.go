package main

import "testing"

func TestF13ListenAddress(t *testing.T) {
	for _, tc := range []struct{ host, want string }{{"", ":8080"}, {"127.0.0.1", "127.0.0.1:8080"}} {
		got, err := f13ListenAddress(tc.host, "8080")
		if err != nil || got != tc.want {
			t.Fatalf("unexpected bind address: %q %v", got, err)
		}
	}
	for _, host := range []string{"0.0.0.0", "::", "localhost", "127.0.0.2", "10.0.0.1"} {
		if _, err := f13ListenAddress(host, "8080"); err == nil {
			t.Fatalf("accepted disallowed bind host: %s", host)
		}
	}
}
