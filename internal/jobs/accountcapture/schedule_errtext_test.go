package accountcapture

import "testing"

// TestScheduleErrorText pins the whole error text, job-name prefix included.
func TestScheduleErrorText(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, table, want string }{
		{"no calendar", "anchor = \"session_close\"\n", "accountcapture: manifest: schedule.calendar is required"},
		{"bad offset", "calendar = \"XNYS\"\nanchor = \"session_close\"\noffset = \"soon\"\n", "accountcapture: manifest: schedule.offset is not a duration"},
		{"zone on session anchor", "calendar = \"XNYS\"\nanchor = \"session_open\"\nzone = \"UTC\"\n",
			"accountcapture: manifest: schedule.zone must be empty for a session anchor"},
		{"time without zone", "calendar = \"XNYS\"\nanchor = \"time\"\noffset = \"7h\"\n", "accountcapture: manifest: schedule.zone is required for the time anchor"},
		{"unknown zone", "calendar = \"XNYS\"\nanchor = \"time\"\nzone = \"Nowhere/City\"\n", "accountcapture: manifest: schedule.zone is unknown"},
		{"offset out of day", "calendar = \"XNYS\"\nanchor = \"time\"\nzone = \"UTC\"\noffset = \"24h\"\n",
			"accountcapture: manifest: schedule.offset must be inside one day for the time anchor"},
		{"unknown anchor", "calendar = \"XNYS\"\nanchor = \"sunrise\"\n", "accountcapture: manifest: schedule.anchor must be session_open, session_close or time"},
		{"bad bound", "calendar = \"XNYS\"\nanchor = \"session_close\"\nrun_bound = \"x\"\n", "accountcapture: manifest: schedule.run_bound is not a duration"},
		{"negative bound", "calendar = \"XNYS\"\nanchor = \"session_close\"\nrun_bound = \"-7m\"\n",
			"accountcapture: manifest: schedule.run_bound must not be negative"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := parseManifest([]byte("version = 1\nid = \"account_capture\"\n[schedule]\n" + tc.table))
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
