package main

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/symbol"
	"github.com/jonboulle/clockwork"
)

// unplannedJob is an idJob whose plan cannot be read, so the pass keeps its gap days.
type unplannedJob struct{ idJob }

func (unplannedJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return nil, "", errors.New("no plan")
}

// The host the scheduler wires asks for a job's today only once the job's slot (the XNYS close for idJob) is past.
func TestConsoleHostCatchUpDueWired(t *testing.T) {
	t.Parallel()
	// covers: A6
	const today = "2026-11-06"
	r, _ := consoleSchedRig(t, &jcQueue{log: &jcLog{}}, nil)
	r.fw = clockwork.NewFakeClockAt(postNow) // before the close
	post := &cuPoster{fakePoster: newFakePoster(), clk: r.fw}
	o, ok := jobRequestOpenersOf(r.a.deps)
	if !ok {
		t.Fatal("no openers")
	}
	o.Poster = func(context.Context, string) (jobrequest.Poster, error) { return post, nil }
	r.a.deps.ext[jobConsoleExtKey] = o
	r.a.deps.ext[extDataHealth] = dataHealthDeps{openCoverage: func(context.Context, string) (coverage.Reader, error) {
		return cuCoverage{days: cuDays, gap: map[string]coverage.State{"obs.earnings_date": coverage.StateMissing},
			only: map[contracts.Day]bool{today: true}}, nil
	}}
	r.a.deps.newCalendar = func(clock.SessionSource) clock.Calendar { return cgSessions{} }
	r.a.deps.newEarningsRefresh = func(
		map[string]sources.EarningsSource, store.EarningsDateWriter, store.EarningsDateReader, []jobs.WatchEntry, clock.Clock, symbol.Translator,
	) (contracts.Job, error) {
		return unplannedJob{idJob{id: jobEarningsRefresh}}, nil
	}
	done := r.start()
	r.waitStarted(t, done)
	defer func() { _ = r.stop(t, done) }()
	rec, ok := r.sched.rec.(*consoleReconciler)
	if !ok || rec.host == nil {
		t.Fatalf("no console host in %T", r.sched.rec)
	}
	queued := func() []string {
		var days []string
		for _, e := range post.enqueued {
			if e.JobID == "earnings_refresh" {
				days = append(days, e.Day)
			}
		}
		return days
	}
	rec.host.catchUpPass(t.Context())
	if got := queued(); len(got) != 0 {
		t.Fatalf("earnings_refresh queued %v before its start", got)
	}
	r.fw.Advance(time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC).Sub(postNow))
	rec.host.catchUpPass(t.Context())
	if got := queued(); !slices.Equal(got, []string{today}) {
		t.Fatalf("earnings_refresh queued %v after its start", got)
	}
}
