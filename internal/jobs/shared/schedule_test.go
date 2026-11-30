package shared

import (
	"testing"
	"time"
)

func TestParseScheduleValid(t *testing.T) {
	cases := []struct {
		name       string
		tab        ScheduleTable
		cal, anc   string
		zone       string
		off, bound time.Duration
		restart    bool
	}{
		{"open", ScheduleTable{Calendar: "XNYS", Anchor: "session_open", Offset: "-30m"}, "XNYS", "session_open", "", -30 * time.Minute, 0, false},
		{"close", ScheduleTable{Calendar: "XNYS", Anchor: "session_close", Offset: "7m", RunBound: "5m", RestartSensitive: true},
			"XNYS", "session_close", "", 7 * time.Minute, 5 * time.Minute, true},
		{"time", ScheduleTable{Calendar: "XNYS", Anchor: "time", Zone: "America/New_York", Offset: "7h30m"},
			"XNYS", "time", "America/New_York", 7*time.Hour + 30*time.Minute, 0, false},
		{"empty", ScheduleTable{}, "", "", "", 0, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := ParseSchedule("job", tc.tab)
			if err != nil {
				t.Fatal(err)
			}
			cal, anc, zone, off := s.Schedule()
			if cal != tc.cal || anc != tc.anc || zone != tc.zone || off != tc.off {
				t.Fatalf("Schedule() = %q %q %q %v", cal, anc, zone, off)
			}
			if s.RunBound() != tc.bound || s.RestartSensitive() != tc.restart {
				t.Fatalf("RunBound=%v RestartSensitive=%v", s.RunBound(), s.RestartSensitive())
			}
		})
	}
}

func TestParseScheduleErrors(t *testing.T) {
	cases := []struct {
		name string
		tab  ScheduleTable
		want string
	}{
		{"no calendar", ScheduleTable{Anchor: "session_close"}, "schedule.calendar is required"},
		{"bad offset", ScheduleTable{Calendar: "X", Anchor: "session_close", Offset: "soon"}, "schedule.offset is not a duration"},
		{"zone on session", ScheduleTable{Calendar: "X", Anchor: "session_open", Zone: "UTC"}, "schedule.zone must be empty for a session anchor"},
		{"time no zone", ScheduleTable{Calendar: "X", Anchor: "time", Offset: "7h"}, "schedule.zone is required for the time anchor"},
		{"unknown zone", ScheduleTable{Calendar: "X", Anchor: "time", Zone: "Nowhere/City"}, "schedule.zone is unknown"},
		{"offset one day", ScheduleTable{Calendar: "X", Anchor: "time", Zone: "UTC", Offset: "24h"}, "schedule.offset must be inside one day for the time anchor"},
		{"negative time offset", ScheduleTable{Calendar: "X", Anchor: "time", Zone: "UTC", Offset: "-1m"},
			"schedule.offset must be inside one day for the time anchor"},
		{"unknown anchor", ScheduleTable{Calendar: "X", Anchor: "sunrise"}, "schedule.anchor must be session_open, session_close or time"},
		{"bad bound", ScheduleTable{Calendar: "X", Anchor: "session_close", RunBound: "x"}, "schedule.run_bound is not a duration"},
		{"negative bound", ScheduleTable{Calendar: "X", Anchor: "session_close", RunBound: "-7m"}, "schedule.run_bound must not be negative"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSchedule("myjob", tc.tab)
			if err == nil {
				t.Fatal("want error")
			}
			if want := "myjob: manifest: " + tc.want; err.Error() != want {
				t.Fatalf("err = %q, want %q", err, want)
			}
		})
	}
}
