package execution

import "testing"

func TestV2AndLegacyPinnedVersions(t *testing.T) {
	zero := 0
	for _, tc := range []struct{ lang, version string }{
		{"python", "3.12.0"}, {"python", "3.12.16"},
		{"go", "1.16.2"}, {"go", "1.27.5"},
		{"javascript", "20.11.1"}, {"javascript", "24.24.0"},
	} {
		r, err := normalize(rawResult{Language: tc.lang, Version: tc.version, Run: &stage{Code: &zero}}, tc.lang)
		if err != nil || r.Verdict != "success" || r.Version != tc.version {
			t.Fatalf("pinned version rejected: %+v, %v", tc, err)
		}
	}
	for _, tc := range []struct{ lang, version string }{{"python", "unknown"}, {"go", "3.12.16"}} {
		if _, err := normalize(rawResult{Language: tc.lang, Version: tc.version, Run: &stage{Code: &zero}}, tc.lang); err == nil {
			t.Fatalf("unexpected version accepted: %+v", tc)
		}
	}
}
