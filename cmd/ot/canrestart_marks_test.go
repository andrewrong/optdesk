package main

import (
	"context"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/positionmarks"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
)

// assembledMarks is the position_marks job of the US market as the wiring builds it from the production constructor.
func assembledMarks(t *testing.T) contracts.Job {
	t.Helper()
	r := newMarkRig(t, true)
	r.a.deps.newCalendar = func(clock.SessionSource) clock.Calendar { return sessionCal{} }
	r.a.deps.newPositionMarks = positionmarks.New
	var got contracts.Job
	rec := r.a.deps.newReconciler
	r.a.deps.newReconciler = func(
		o store.OpsLedger, s store.SchedulerLedger, c clock.Calendar, k clockwork.Clock, js []contracts.Job, w runner.WindowRule, kr runner.KeyRunner,
	) (runner.Reconciler, runner.Backfiller) {
		for _, j := range js {
			if j.ID() == "position_marks" {
				got = j
			}
		}
		return rec(o, s, c, k, js, w, kr)
	}
	if err := runWired(r.a, []string{"--day", "2026-11-06"}); err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("position_marks is not assembled")
	}
	return got
}

// storedState is the row the ticker writes for j at now over sessionCal (close 20:00 UTC every day): the next start after
// now and the first window end after now, the end being the session close plus the close offset of Window().
func storedState(t *testing.T, j contracts.Job, now time.Time) store.JobState {
	t.Helper()
	cal, anchor, zone, off := j.(runner.Scheduled).Schedule()
	slot := runner.Slot{JobID: j.ID(), CalendarID: cal, Anchor: anchor, Zone: zone, Offset: off}
	starts, err := sched.NextStarts(context.Background(), sessionCal{}, []runner.Slot{slot}, now.Add(-48*time.Hour), 6)
	if err != nil {
		t.Fatal(err)
	}
	st := store.JobState{JobID: j.ID(), RestartSensitive: j.(runner.RestartSensitive).RestartSensitive()}
	var closeOffset time.Duration
	if w, ok := j.(runner.Windowed); ok {
		_, _, closeOffset = w.Window()
	}
	for _, s := range starts {
		if st.NextStart.IsZero() && s.At.After(now) {
			st.NextStart = s.At
		}
		day := time.Date(s.At.Year(), s.At.Month(), s.At.Day(), 20, 0, 0, 0, time.UTC)
		if end := day.Add(closeOffset); st.WindowEnd.IsZero() && end.After(now) {
			st.WindowEnd = end
		}
	}
	return st
}

func blockedAt(t *testing.T, j contracts.Job, now time.Time) string {
	t.Helper()
	return restartBlocker(store.SchedulerStatus{Jobs: []store.JobState{storedState(t, j, now)}}, now)
}

// 10:00 in New York on Friday 2026-11-06 is 15:00 UTC; the slot (close 20:00 UTC + 40m) is hours away.
// covers: A3
func TestCanRestartPositionMarksMorning(t *testing.T) {
	t.Parallel()
	j := assembledMarks(t)
	if got := blockedAt(t, j, time.Date(2026, 11, 6, 15, 0, 0, 0, time.UTC)); got != "" {
		t.Errorf("a restart at 10:00 New York is blocked: %s", got)
	}
}

// The slot is 20:40 UTC and the window ends 20:50 UTC (close + 40m slot + 10m run bound).
// covers: A4
func TestCanRestartPositionMarksRunWindow(t *testing.T) {
	t.Parallel()
	j := assembledMarks(t)
	for _, c := range []struct {
		at      time.Time
		blocked bool
	}{
		{time.Date(2026, 11, 6, 20, 39, 0, 0, time.UTC), false},
		{time.Date(2026, 11, 6, 20, 40, 0, 0, time.UTC), true},
		{time.Date(2026, 11, 6, 20, 45, 0, 0, time.UTC), true},
		{time.Date(2026, 11, 6, 20, 51, 0, 0, time.UTC), false},
	} {
		got := blockedAt(t, j, c.at)
		if (got != "") != c.blocked {
			t.Errorf("at %s blocked=%q, want blocked %v", c.at.Format(time.RFC3339), got, c.blocked)
		}
	}
}
