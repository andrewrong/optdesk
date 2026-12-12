package quotesnapshot

import (
	"strings"
	"testing"
	"time"
)

func TestEmbeddedSchedule(t *testing.T) {
	t.Parallel()
	j, err := build(manifestBytes, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules := j.Rules()
	cal, anchor, zone, offset := rules.Calendar, rules.Anchor, rules.Zone, rules.Offset
	if cal != "XNYS" || anchor != "time" || zone != "America/New_York" || offset != 9*time.Hour+45*time.Minute {
		t.Fatalf("Schedule() = (%q, %q, %q, %v)", cal, anchor, zone, offset)
	}
	if got := rules.RunBound; got != 16*time.Minute {
		t.Fatalf("RunBound = %v", got)
	}
	if got := rules.RestartSensitive; got != false {
		t.Fatalf("RestartSensitive = %v", got)
	}
}

func TestBadScheduleTable(t *testing.T) {
	t.Parallel()
	head, _, ok := strings.Cut(string(manifestBytes), "\n[schedule]")
	if !ok {
		t.Fatal("embedded manifest has no [schedule] table")
	}
	cases := []struct {
		name  string
		table string
		key   string
		value string
	}{
		{"unknown anchor", "calendar = \"XNYS\"\nanchor = \"sunrise\"\n", "schedule.anchor", "sunrise"},
		{"time without zone", "calendar = \"XNYS\"\nanchor = \"time\"\noffset = \"7h\"\n", "schedule.zone", ""},
		{"negative bound", "calendar = \"XNYS\"\nanchor = \"session_close\"\nrun_bound = \"-7m\"\n", "schedule.run_bound", "-7m"},
		{"no calendar", "anchor = \"session_close\"\n", "schedule.calendar", ""},
		{"bad offset", "calendar = \"XNYS\"\nanchor = \"session_close\"\noffset = \"soon\"\n", "schedule.offset", "soon"},
		{"zone on a session anchor", "calendar = \"XNYS\"\nanchor = \"session_open\"\nzone = \"UTC\"\n", "schedule.zone", "UTC"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := build([]byte(head+"\n[schedule]\n"+tc.table), nil, nil, nil, nil)
			if err == nil {
				t.Fatal("want an error")
			}
			if !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("error %q does not name %s", err, tc.key)
			}
			if tc.value != "" && strings.Contains(err.Error(), tc.value) {
				t.Fatalf("error %q carries the value", err)
			}
		})
	}
}

func TestEmbeddedRepeatAndKeyDue(t *testing.T) {
	t.Parallel()
	j, err := build(manifestBytes, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules := j.Rules()
	every, span := rules.Every, rules.Span
	if every != 15*time.Minute || span != 5*time.Hour+45*time.Minute {
		t.Fatalf("Repeat() = (%v, %v)", every, span)
	}
	at, ok := j.KeyDueAt("2026-11-05", "1230")
	if !ok || at.UTC().Format(time.RFC3339) != "2026-11-05T17:30:00Z" {
		t.Fatalf("KeyDueAt = %v, %v", at, ok)
	}
}
