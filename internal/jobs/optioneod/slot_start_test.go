package optioneod

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// slotInstant is the New York wall time at which the manifest's schedule starts the job on a day with the given close.
func slotInstant(t *testing.T, data []byte, closeAt time.Time) string {
	t.Helper()
	j, err := build(data, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules := j.Rules()
	calID, offset := rules.Calendar, rules.Offset
	cal := fakeCalendar{close: map[string]time.Time{calID: closeAt}, open: map[string]time.Time{calID: closeAt.Add(-6*time.Hour - 30*time.Minute)}}
	s, err := cal.Session(context.Background(), calID, contracts.Day("2026-11-09"))
	if err != nil {
		t.Fatal(err)
	}
	return s.CloseAt.Add(offset).In(j.loc).Format("1504")
}

func TestUSOptionEODStartsAt1300(t *testing.T) {
	t.Parallel()
	// covers: A1
	got := slotInstant(t, manifestBytes, time.Date(2026, 11, 9, 21, 0, 0, 0, time.UTC))
	if got != "1300" {
		t.Fatalf("ordinary day start %s, want 1300", got)
	}
}

func TestUSOptionEODHalfDayStartsAt1100(t *testing.T) {
	t.Parallel()
	// covers: A2
	// Half day: close 13:00 EST; the window opens 90 minutes after the 09:30 open, so the start is 11:00.
	j, err := build(manifestBytes, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	rules := j.Rules()
	offset := rules.Offset
	closeAt := time.Date(2026, 11, 27, 18, 0, 0, 0, time.UTC)
	openAt := time.Date(2026, 11, 27, 14, 30, 0, 0, time.UTC)
	start := closeAt.Add(offset)
	openOffset := rules.Window.OpenOffset
	if floor := openAt.Add(openOffset); start.Before(floor) {
		start = floor
	}
	if got := start.In(j.loc).Format("1504"); got != "1100" {
		t.Fatalf("half day start %s, want 1100", got)
	}
}

func TestJPAndIndexOptionEODStartUnchanged(t *testing.T) {
	t.Parallel()
	// covers: A3
	if got := slotInstant(t, manifestIndexBytes, time.Date(2026, 11, 9, 21, 0, 0, 0, time.UTC)); got != "1545" {
		t.Fatalf("index start %s, want 1545", got)
	}
	if got := slotInstant(t, manifestJPBytes, time.Date(2026, 11, 9, 6, 30, 0, 0, time.UTC)); got != "1515" {
		t.Fatalf("jp start %s, want 1515", got)
	}
}
