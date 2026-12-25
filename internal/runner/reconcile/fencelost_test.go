package reconcile

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// A run cut by a lost fence writes nothing more, so its row stays running for the next start to close as a
// planned stop. The console's own context passes the cause on.
func TestRunKeyCutByLostFenceWritesNothing(t *testing.T) {
	// covers: A2
	t.Parallel()
	for _, console := range []bool{false, true} {
		clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
		job := newBlockJob(contracts.JobResult{Returned: 2})
		led := newRkLedger()
		ctx, cancel := context.WithCancelCause(context.Background())
		runCtx, stop := ctx, func() {}
		if console {
			runCtx, stop = consoleCtx(ctx)
		}
		out := startRunKey(t, runCtx, led, clk, job, job.started, clk.Now().Add(time.Hour))
		cancel(shared.ErrFenceLost)
		r := <-out
		stop()
		if !errors.Is(r.err, shared.ErrFenceLost) {
			t.Fatalf("console %v: err %v", console, r.err)
		}
		if n := len(led.rows); n != 1 {
			t.Fatalf("console %v: %d run rows written, want the start row only", console, n)
		}
		if row := <-led.rows; row.Status != store.RunRunning {
			t.Fatalf("console %v: row %s", console, row.Status)
		}
	}
}

// lostFenceJob loses the fence while it runs.
type lostFenceJob struct {
	*fakeJob
	cancel context.CancelCauseFunc
}

func (j *lostFenceJob) Run(ctx context.Context, d contracts.Day, k []contracts.ExpectedKey) contracts.JobResult {
	j.cancel(shared.ErrFenceLost)
	return j.fakeJob.Run(ctx, d, k)
}

// The job-run row gets no progress of the cut key and stays open; the next start closes it (CloseOpen).
func TestRunRowNotClosedOnLostFence(t *testing.T) {
	// covers: A2
	t.Parallel()
	rl := &fakeRunLedger{}
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	job := &lostFenceJob{fakeJob: &fakeJob{keys: []contracts.ExpectedKey{keyA}}, cancel: cancel}
	rec := detRec(newLedger(), detClock(), job)
	WithJobRunLedger(rec, rl)
	spawn := runner.Spawn(func(_ string, run func(ctx context.Context)) { run(ctx) })

	_ = rec.ReconcileDetached(context.Background(), detDay, spawn)
	for _, op := range rl.ops() {
		if op == "progress" || op == "close" {
			t.Fatalf("the row was written without the fence: %v", rl.ops())
		}
	}
}

// A key asked for after the fence is already lost is not run and gets no run row.
func TestRunKeyAfterLostFenceWritesNothing(t *testing.T) {
	// covers: A2
	t.Parallel()
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T22:00:00Z"))
	led := newRkLedger()
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(shared.ErrFenceLost)
	job := &fakeJob{keys: []contracts.ExpectedKey{keyA}}

	_, err := NewKeyRunner(led, nil, clk).RunKey(ctx, job, rkDay, keyA, 1, time.Time{}, clk.Now().Add(time.Hour), "")

	if !errors.Is(err, shared.ErrFenceLost) {
		t.Fatalf("err %v", err)
	}
	if n := len(led.rows); n != 0 {
		t.Fatalf("%d run rows written after the fence was lost", n)
	}
}

// The run lease of the shared owner is not released after a lost fence: another scheduler may hold the fence and
// own the row of that name by now.
func TestLeaseNotReleasedOnLostFence(t *testing.T) {
	// covers: A2
	t.Parallel()
	led := &spyLedger{fakeLedger: newLedger()}
	rec := detRec(led.fakeLedger, detClock(), &fakeJob{keys: []contracts.ExpectedKey{keyA}})
	rec.ledger = led
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	spawn := runner.Spawn(func(string, func(context.Context)) { cancel(shared.ErrFenceLost) })

	_ = rec.ReconcileDetached(ctx, detDay, spawn)

	if led.acquired.Load() != 1 {
		t.Fatalf("lease acquired %d times", led.acquired.Load())
	}
	if n := led.released.Load(); n != 0 {
		t.Fatalf("lease released %d times without the fence", n)
	}
}
