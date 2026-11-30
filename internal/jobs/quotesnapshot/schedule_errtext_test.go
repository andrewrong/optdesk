package quotesnapshot

import (
	"strings"
	"testing"
)

// TestScheduleErrorText pins the whole error text, job-name prefix included.
func TestScheduleErrorText(t *testing.T) {
	t.Parallel()
	head, _, ok := strings.Cut(string(manifestBytes), "\n[schedule]")
	if !ok {
		t.Fatal("embedded manifest has no [schedule] table")
	}
	cases := []struct{ name, table, want string }{
		{"no calendar", "anchor = \"session_close\"\n", "quotesnapshot: manifest: schedule.calendar is required"},
		{"bad offset", "calendar = \"XNYS\"\nanchor = \"session_close\"\noffset = \"soon\"\n", "quotesnapshot: manifest: schedule.offset is not a duration"},
		{"zone on session anchor", "calendar = \"XNYS\"\nanchor = \"session_open\"\nzone = \"UTC\"\n",
			"quotesnapshot: manifest: schedule.zone must be empty for a session anchor"},
		{"time without zone", "calendar = \"XNYS\"\nanchor = \"time\"\noffset = \"7h\"\n", "quotesnapshot: manifest: schedule.zone is required for the time anchor"},
		{"unknown zone", "calendar = \"XNYS\"\nanchor = \"time\"\nzone = \"Nowhere/City\"\n", "quotesnapshot: manifest: schedule.zone is unknown"},
		{"offset out of day", "calendar = \"XNYS\"\nanchor = \"time\"\nzone = \"UTC\"\noffset = \"24h\"\n",
			"quotesnapshot: manifest: schedule.offset must be inside one day for the time anchor"},
		{"unknown anchor", "calendar = \"XNYS\"\nanchor = \"sunrise\"\n", "quotesnapshot: manifest: schedule.anchor must be session_open, session_close or time"},
		{"bad bound", "calendar = \"XNYS\"\nanchor = \"session_close\"\nrun_bound = \"x\"\n", "quotesnapshot: manifest: schedule.run_bound is not a duration"},
		{"negative bound", "calendar = \"XNYS\"\nanchor = \"session_close\"\nrun_bound = \"-7m\"\n",
			"quotesnapshot: manifest: schedule.run_bound must not be negative"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := build([]byte(head+"\n[schedule]\n"+tc.table), nil, nil, nil, nil)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}
