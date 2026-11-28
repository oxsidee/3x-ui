package version

import "testing"

func TestCompareRejectsUnexpectedFormats(t *testing.T) {
	if _, ok := Compare("latest", "2.9.3"); ok {
		t.Fatal("expected non-semver latest tag to be rejected")
	}
	if _, ok := Compare("v2.9", "2.9.3"); ok {
		t.Fatal("expected short version to be rejected")
	}
}

func TestCompareOrdersForkReleases(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"3.11.0-isc.2", "3.11.0-isc.1", 1},
		{"3.11.0-isc.2", "3.11.0-isc.10", -1},
		{"3.11.0-isc.1", "3.11.0", 1},
		{"3.12.0-isc.1", "3.11.0-isc.9", 1},
		{"v3.11.0-isc.3", "3.11.0-isc.3", 0},
	} {
		got, ok := Compare(tc.a, tc.b)
		if !ok || got != tc.want {
			t.Errorf("Compare(%q, %q) = %d, %v; want %d", tc.a, tc.b, got, ok, tc.want)
		}
	}
	if _, ok := Compare("3.11.0-isc.x", "3.11.0"); ok {
		t.Error("a malformed fork suffix was accepted")
	}
}
