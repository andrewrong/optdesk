package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// dueJob is a job with a schedule of its own.
type dueJob struct {
	contracts.Job
	id    string
	rules runner.JobRules
}

func (j dueJob) ID() string             { return j.id }
func (j dueJob) Rules() runner.JobRules { return j.rules }

// lateJob starts two hours after the XNYS close: 23:00 UTC on a November session of cgSessions.
func lateJob(id string) dueJob {
	return dueJob{id: id, rules: runner.JobRules{Scheduled: true, Calendar: "XNYS", Anchor: "session_close", Offset: 2 * time.Hour}}
}

// newDueRig is a rig whose clock reads at,: the dataset ds misses the days.
func newDueRig(t *testing.T, at time.Time, ds string, days ...contracts.Day) *cuRig {
	t.Helper()
	only := map[contracts.Day]bool{}
	for _, d := range days {
		only[d] = true
	}
	r := newCURig(t, cuCoverage{days: cuDays, gap: map[string]coverage.State{ds: coverage.StateMissing}, only: only})
	r.clk.Advance(at.Sub(r.clk.Now()))
	return r
}

// 22:00 UTC on 2026-11-06: after the XNYS close, before the start of lateJob.
var beforeStart = time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)

func TestCatchUpSkipsJobBeforeItsStart(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := newDueRig(t, beforeStart, "strategy.result", "2026-11-06")
	r.host.setSchedule([]contracts.Job{lateJob("book_risk")}, cgSessions{})
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("book_risk"); len(got) != 0 {
		t.Fatalf("book_risk queued %v before its start", got)
	}
	assertLogs(t, r.out.String(), "skipped_not_due=1")
}

func TestCatchUpRequestsJobAfterItsStart(t *testing.T) {
	t.Parallel()
	r := newDueRig(t, beforeStart.Add(time.Hour), "strategy.result", "2026-11-06")
	r.host.setSchedule([]contracts.Job{lateJob("book_risk")}, cgSessions{})
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("book_risk"); !slices.Equal(got, []string{"2026-11-06"}) {
		t.Fatalf("book_risk queued %v, want today at its start", got)
	}
}

func assertLogs(t *testing.T, log string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(log, w) {
			t.Errorf("log %q lacks %q", log, w)
		}
	}
}

func TestCatchUpNotDueTodayLetsOlderDayThrough(t *testing.T) {
	t.Parallel()
	// covers: A3
	r := newDueRig(t, beforeStart, "obs.series_point", "2026-11-04", "2026-11-05", "2026-11-06")
	r.host.setSchedule([]contracts.Job{lateJob("fred_series")}, cgSessions{})
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("fred_series"); !slices.Equal(got, []string{"2026-11-05"}) {
		t.Fatalf("fred_series queued %v, want the newest older gap day", got)
	}
}

func TestCatchUpCalendarErrorSkipsTodayOnly(t *testing.T) {
	t.Parallel()
	// covers: A4
	r := newDueRig(t, beforeStart, "strategy.result", "2026-11-04", "2026-11-05", "2026-11-06")
	r.host.setSchedule([]contracts.Job{lateJob("book_risk")}, &failCal{err: errors.New("session source down")})
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("book_risk"); !slices.Equal(got, []string{"2026-11-04", "2026-11-05"}) {
		t.Fatalf("book_risk queued %v, want the past days only", got)
	}
	assertLogs(t, r.out.String(), "level=WARN", "session source down", "skipped_not_due=1")
}

func TestCatchUpRepeatedGapWaitsSevenDays(t *testing.T) {
	t.Parallel()
	// covers: A5
	const day = "2026-11-02"
	r := newDueRig(t, postNow, "obs.fundamental_fact", day)
	// three finished requests on three New York days, the newest on 11-05, a day before the clock.
	last := postNow.AddDate(0, 0, -1)
	for i, state := range []jobrequest.State{jobrequest.StateDone, jobrequest.StateFailed, jobrequest.StateDone} {
		r.post.rows = append(r.post.rows, jobrequest.Row{ID: int64(3 - i), State: state, RequestedAt: last.AddDate(0, 0, -i),
			Request: jobrequest.Request{JobID: "fundamentals", Day: day}})
	}
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("fundamentals"); len(got) != 0 {
		t.Fatalf("queued %v after three days of requests", got)
	}
	assertLogs(t, r.out.String(), "skipped_repeated=1")
	r.clk.Advance(last.AddDate(0, 0, 7).Sub(r.clk.Now()) - time.Minute)
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("fundamentals"); len(got) != 0 {
		t.Fatalf("queued %v before seven days", got)
	}
	r.clk.Advance(time.Minute)
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("fundamentals"); !slices.Equal(got, []string{day}) {
		t.Fatalf("queued %v seven days after the newest request", got)
	}
}

func TestCatchUpTwoDaysOfRequestsDoNotWait(t *testing.T) {
	t.Parallel()
	const day = "2026-11-02"
	r := newDueRig(t, postNow, "obs.fundamental_fact", day)
	// three requests on two New York days.
	for i, at := range []time.Duration{24 * time.Hour, 48 * time.Hour, 49 * time.Hour} {
		r.post.rows = append(r.post.rows, jobrequest.Row{ID: int64(3 - i), State: jobrequest.StateDone, RequestedAt: postNow.Add(-at),
			Request: jobrequest.Request{JobID: "fundamentals", Day: day}})
	}
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("fundamentals"); !slices.Equal(got, []string{day}) {
		t.Fatalf("queued %v, want the day again", got)
	}
}

func TestCatchUpRepeatedGapLetsOlderDayThrough(t *testing.T) {
	t.Parallel()
	// covers: A5
	r := newDueRig(t, postNow, "obs.series_point", "2026-11-02", "2026-11-03")
	// the newest gap day is waiting: finished requests on three New York days.
	for i := range 3 {
		r.post.rows = append(r.post.rows, jobrequest.Row{ID: int64(3 - i), State: jobrequest.StateDone,
			RequestedAt: postNow.AddDate(0, 0, -1-i), Request: jobrequest.Request{JobID: "fred_series", Day: "2026-11-03"}})
	}
	r.host.catchUpPass(t.Context())
	if got := r.enqueuedOf("fred_series"); !slices.Equal(got, []string{"2026-11-02"}) {
		t.Fatalf("fred_series queued %v, want the older gap day", got)
	}
}
