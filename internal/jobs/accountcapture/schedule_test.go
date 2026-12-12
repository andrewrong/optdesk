package accountcapture

import (
	"strings"
	"testing"
	"time"
)

func TestEmbeddedSchedule(t *testing.T) {
	t.Parallel()
	m, err := parseManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	j := &job{m: m}
	r := j.Rules()
	if r.Calendar != "XNYS" || r.Anchor != "session_close" || r.Zone != "" || r.Offset != 30*time.Minute {
		t.Fatalf("Rules() = %+v", r)
	}
	if r.RunBound != 10*time.Minute || !r.RestartSensitive {
		t.Fatalf("RunBound %v RestartSensitive %v", r.RunBound, r.RestartSensitive)
	}
}

func TestBadScheduleTable(t *testing.T) {
	t.Parallel()
	cases := map[string]struct{ table, key string }{
		"unknown anchor": {"calendar = \"XNYS\"\nanchor = \"sunrise\"\n", "schedule.anchor"},
		"no calendar":    {"anchor = \"session_close\"\n", "schedule.calendar"},
		"negative bound": {"calendar = \"XNYS\"\nanchor = \"session_close\"\nrun_bound = \"-7m\"\n", "schedule.run_bound"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := parseManifest([]byte("version = 1\nid = \"account_capture\"\n[schedule]\n" + tc.table))
			if err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestWindowContainsFirstRun(t *testing.T) {
	t.Parallel()
	m, err := parseManifest(manifestBytes)
	if err != nil {
		t.Fatal(err)
	}
	j := &job{m: m}
	r := j.Rules()
	w := r.Window
	if w == nil || w.CalendarID != "XNYS" || w.OpenOffset != 0 {
		t.Fatalf("Window = %+v", w)
	}
	if w.CloseOffset <= r.Offset {
		t.Fatalf("close offset %v does not contain the slot at close+%v", w.CloseOffset, r.Offset)
	}
}
