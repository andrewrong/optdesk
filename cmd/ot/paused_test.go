package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/dividendcapture"
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
	"github.com/andrewrong/optdesk/internal/jobs/underlyingresolve"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/jonboulle/clockwork"
)

// pausedLedger hands the job states of every write to the test.
type pausedLedger struct {
	store.SchedulerLedger
	states chan []store.JobState
}

func (l pausedLedger) PutJobStates(ctx context.Context, s []store.JobState) error {
	select {
	case l.states <- slices.Clone(s):
	case <-ctx.Done():
	}
	return nil
}

type noCursorOps struct{ store.OpsLedger }

func (noCursorOps) Cursor(context.Context) (store.Cursor, error) {
	return store.Cursor{}, errors.New("no cursor")
}

// pausedJobs are the ids of states that are left out for the broker.
func pausedJobs(states []store.JobState) []string {
	var out []string
	for _, s := range states {
		if s.DisabledReason == reasonBrokerDown {
			out = append(out, s.JobID)
		}
	}
	return out
}

func TestBrokerBackReenablesJobsWithinAMinute(t *testing.T) {
	t.Parallel()
	// covers: A3
	r := newSchedRig(t, strings.Replace(fullEnv, "master-dsn", hoursMarker, 1)+underlying.DSNEnvResolve+"=resolve-dsn\n")
	d := &r.a.deps
	d.newCalendar = func(clock.SessionSource) clock.Calendar { return &jpCal{last: jpLastDay} }
	d.withResolveMarket = underlyingresolve.WithMarket
	var up atomic.Bool
	dial := d.dialBroker
	d.dialBroker = func(ctx context.Context, path string, o broker.Options) (broker.Broker, error) {
		if !up.Load() {
			return nil, errors.New("no socket")
		}
		return dial(ctx, path, o)
	}
	// dividend_capture dials a reference client and iv_history a history client, both over the same socket.
	d.newReference = func(context.Context, string, broker.Options) (broker.ReferenceClient, error) {
		if !up.Load() {
			return nil, errors.New("no socket")
		}
		return &divRef{}, nil
	}
	d.newHistory = func(context.Context, string, broker.Options) (broker.HistoryClient, error) {
		if !up.Load() {
			return nil, errors.New("no socket")
		}
		return fakeHistory{&barRec{}}, nil
	}
	d.openDividend = func(context.Context, string) (dividend.Store, error) { return &divStore{}, nil }
	d.newDividendCapture = func(
		broker.ReferenceClient, store.InstrumentResolver, dividend.Writer, dividend.Reader, []jobs.WatchEntry, clock.Clock,
	) (contracts.Job, error) {
		return idJob{id: jobDividendCapture}, nil
	}
	d.withDividendMarket = testMarket(dividendcapture.WithMarket)
	d.withIvHistoryMarket = ivhistory.WithMarket
	clk := clockwork.NewFakeClockAt(time.Date(2026, 12, 25, 12, 31, 14, 0, time.UTC)) // the ticker's own clock
	led := pausedLedger{states: make(chan []store.JobState, 64)}
	fake := d.newScheduler
	d.newScheduler = func(
		fence store.Fence, sl store.SchedulerLedger, ops store.OpsLedger, cal clock.Calendar, fw clockwork.Clock,
		rec runner.Reconciler, gaps runner.GapSyncer, jobs []contracts.Job, disabled map[string]string, exe runner.ExecIdentityFunc,
	) runner.Scheduler {
		fake(fence, sl, ops, cal, fw, rec, gaps, jobs, disabled, exe) // closes r.built
		close(r.sched.started)                                        // the real ticker is returned itself, as production has it
		return sched.New(fence, led, noCursorOps{}, cal, clk, rec, nil, jobs, disabled, exe)
	}
	done := r.start()
	r.waitStarted(t, done)
	guard, cancel := context.WithTimeout(t.Context(), 10*time.Second) // only ends a failing test
	defer cancel()
	var first []store.JobState
	select {
	case first = <-led.states:
	case <-guard.Done():
		t.Fatal("no job states at start")
	}
	for _, id := range []string{jobOptionEod, jobQuoteSnapshot, "spot_refresh_us", "underlying_resolve", "underlying_resolve_jp",
		jobDividendCapture, jobDividendCapture + "_jp", jobIvHistory, jobIvHistory + "_jp"} {
		if !slices.Contains(pausedJobs(first), id) {
			t.Fatalf("%s is not paused at start: %v", id, pausedJobs(first))
		}
	}
	up.Store(true)
	left := pausedJobs(first)
	look := func(s []store.JobState) { left = pausedJobs(s) }
	for range 12 { // one minute in steps of 5 seconds
		if err := clk.BlockUntilContext(guard, 1); err != nil {
			t.Fatal(err)
		}
		clk.Advance(5 * time.Second)
		select {
		case s := <-led.states:
			look(s)
		default:
		}
	}
	for len(left) > 0 {
		select {
		case s := <-led.states:
			look(s)
		case <-guard.Done():
			t.Fatalf("still paused a minute after the broker is back: %v", left)
		}
	}
	if err := r.stop(t, done); err != nil {
		t.Fatal(err)
	}
}

// jobGapLedger holds open gaps in memory.
type jobGapLedger struct {
	store.SchedulerLedger
	open []store.Gap
}

func (l *jobGapLedger) Status(context.Context) (store.SchedulerStatus, error) {
	return store.SchedulerStatus{Gaps: slices.Clone(l.open)}, nil
}

func (l *jobGapLedger) ClearGap(_ context.Context, g store.Gap) error {
	l.open = slices.DeleteFunc(l.open, func(o store.Gap) bool { return o.JobID == g.JobID && o.Day == g.Day })
	return nil
}

// The syncer the scheduler gets is wrapped by the notify and fault passes: the clearing of job gaps goes through both.
func TestRecoveredJobGapsClearedThroughProductionSyncer(t *testing.T) {
	t.Parallel()
	// covers: A4
	led := &jobGapLedger{open: []store.Gap{
		{JobID: jobOptionEod, Day: "2026-12-18", Reason: "preflight_failed"},
		{JobID: jobFxRefresh, Day: "2026-12-21", Reason: "preflight_failed"},
	}}
	inner := newGapSyncers(sched.NewGapSyncer, sched.NewKeyGapSyncer).Full(noCursorOps{}, led, clockwork.NewFakeClock())
	var syn runner.GapSyncer = notifyingGaps{inner: inner}
	c, ok := syn.(sched.JobGapClearer)
	if !ok {
		t.Fatal("the syncer of the scheduler cannot clear job gaps")
	}
	if err := c.ClearJobGaps(t.Context(), map[string]string{jobFxRefresh: reasonBrokerDown}); err != nil {
		t.Fatal(err)
	}
	want := []store.Gap{{JobID: jobFxRefresh, Day: "2026-12-21", Reason: "preflight_failed"}}
	if !slices.Equal(led.open, want) {
		t.Fatalf("open gaps = %+v", led.open)
	}
}
