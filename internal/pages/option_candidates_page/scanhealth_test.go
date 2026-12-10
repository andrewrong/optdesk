package option_candidates_page_test

import (
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
)

func healthOf(t *testing.T, r option_candidates_page.ScanProgressRead) string {
	t.Helper()
	got, raw := scanProgressOf(t, fixedScan(r))
	if len(got) != 1 {
		t.Fatalf("entries = %+v", got)
	}
	if got[0].Health == nil {
		if strings.Contains(string(raw["scan_progress"]), `"health"`) {
			t.Fatalf("health present as null: %s", raw["scan_progress"])
		}
		return ""
	}
	return *got[0].Health
}

func TestScanHealthEnded(t *testing.T) {
	t.Parallel()
	// covers: A3
	cases := []struct {
		name            string
		planned, usable int
		want            string
	}{
		{"exactly 80 percent", 10, 8, "ok"},
		{"all usable", 10, 10, "ok"},
		{"just under 80 percent", 10, 7, "check"},
		{"none usable", 5, 0, "check"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := healthOf(t, option_candidates_page.ScanProgressRead{Market: "us", Planned: tc.planned, Captured: tc.planned, Usable: tc.usable})
			if got != tc.want {
				t.Fatalf("health = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestScanHealthUsableNotRows(t *testing.T) {
	t.Parallel()
	// covers: A4
	got := healthOf(t, option_candidates_page.ScanProgressRead{Market: "jp", Planned: 10, Captured: 10, Usable: 0})
	if got != "check" {
		t.Fatalf("health = %q, want check", got)
	}
}

func TestScanHealthAbsentWhileScanning(t *testing.T) {
	t.Parallel()
	// covers: A5
	got := healthOf(t, option_candidates_page.ScanProgressRead{Market: "us", Planned: 10, Captured: 10, Usable: 10, Running: true})
	if got != "" {
		t.Fatalf("health = %q while scanning", got)
	}
}
