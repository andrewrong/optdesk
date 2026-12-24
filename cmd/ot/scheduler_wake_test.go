package main

import (
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

type nextWaker interface {
	NextWake() (at time.Time, reason string, ok bool)
}

// wakingRec is a fakeRec that says when to check next.
type wakingRec struct {
	fakeRec
	at time.Time
}

func (r wakingRec) NextWake() (time.Time, string, bool) { return r.at, "due", true }

// The reconciler the ticker of ot scheduler holds passes on the next wake of the reconciler built for the jobs,
// and the production constructor builds one that has it.
func TestSchedulerNextWakeWired(t *testing.T) {
	t.Parallel()
	// covers: A7
	want := time.Date(2026, 11, 6, 21, 0, 0, 0, time.UTC)
	r := newSchedRig(t, fullEnv)
	r.a.deps.newReconciler = func(
		store.OpsLedger, store.SchedulerLedger, clock.Calendar, clockwork.Clock, []contracts.Job, runner.WindowRule, runner.KeyRunner,
	) (runner.Reconciler, runner.Backfiller) {
		return wakingRec{mu: &r.mu, last: &r.reconned, at: want}, nil
	}
	done := r.start()
	r.waitStarted(t, done)
	defer func() { _ = r.stop(t, done) }()
	w, ok := r.sched.rec.(nextWaker)
	if !ok {
		t.Fatalf("%T does not say when to check next", r.sched.rec)
	}
	if at, reason, known := w.NextWake(); !known || !at.Equal(want) || reason != "due" {
		t.Fatalf("NextWake = %v %q %v, want %v \"due\" true", at, reason, known, want)
	}
	built, _ := reconcile.NewReconciler(nil, nil, nil, clockwork.NewFakeClock(), nil, runner.WindowRule{}, nil)
	if _, ok := built.(nextWaker); !ok {
		t.Fatalf("%T does not say when to check next", built)
	}
}
