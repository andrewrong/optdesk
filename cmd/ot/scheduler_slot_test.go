package main

import (
	"context"
	"slices"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

type slotCheck interface {
	CheckSlot(ctx context.Context, day contracts.Day, jobIDs []string, spawn runner.Spawn) error
}

// slottingRec is a fakeRec with a slot check that records the job ids.
type slottingRec struct {
	fakeRec
	ids *[]string
}

func (r slottingRec) CheckSlot(_ context.Context, _ contracts.Day, ids []string, _ runner.Spawn) error {
	*r.ids = ids
	return nil
}

// The reconciler the ticker of ot scheduler holds passes a slot check on to the reconciler built for the jobs, and
// the production constructor builds one that has it.
func TestSchedulerSlotCheckWired(t *testing.T) {
	t.Parallel()
	// covers: A2
	var got []string
	r := newSchedRig(t, fullEnv)
	r.a.deps.newReconciler = func(
		store.OpsLedger, store.SchedulerLedger, clock.Calendar, clockwork.Clock, []contracts.Job, runner.WindowRule, runner.KeyRunner,
	) (runner.Reconciler, runner.Backfiller) {
		return slottingRec{mu: &r.mu, last: &r.reconned, ids: &got}, nil
	}
	done := r.start()
	r.waitStarted(t, done)
	defer func() { _ = r.stop(t, done) }()
	c, ok := r.sched.rec.(slotCheck)
	if !ok {
		t.Fatalf("%T has no slot check", r.sched.rec)
	}
	if err := c.CheckSlot(context.Background(), "2026-11-06", []string{"spot_refresh_us"}, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"spot_refresh_us"}) {
		t.Fatalf("the built reconciler got %v", got)
	}
	built, _ := reconcile.NewReconciler(nil, nil, nil, clockwork.NewFakeClock(), nil, runner.WindowRule{}, nil)
	if _, ok := built.(slotCheck); !ok {
		t.Fatalf("%T has no slot check", built)
	}
}
