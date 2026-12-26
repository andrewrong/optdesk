package reconcile

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// ledgeredJob is a fakeJob the work ledger decides: verdicts is asked for every key.
type ledgeredJob struct {
	*fakeJob
	verdict runner.LedgerVerdict
	asked   *atomic.Int32
}

func (j ledgeredJob) LedgerCheck(ctx context.Context) context.Context { return ctx }

func (j ledgeredJob) LedgerVerdict(context.Context, contracts.Day, contracts.ExpectedKey) (runner.LedgerVerdict, error) {
	j.asked.Add(1)
	return j.verdict, nil
}

func ledgered(state runner.LedgerState) ledgeredJob {
	return ledgeredJob{fakeJob: &fakeJob{keys: []contracts.ExpectedKey{keyA}},
		verdict: runner.LedgerVerdict{State: state}, asked: new(atomic.Int32)}
}

// A key that waits for an input gets no run, no wake-up and no further look for hours.
func TestLedgerKeyWaitingOnInputHasNoTimer(t *testing.T) {
	t.Parallel()
	// covers: A2
	job := ledgered(runner.LedgerWaiting)
	_, clk, rec := wakeSetup(job)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "", "")
	asked := job.asked.Load()

	clk.Advance(6 * time.Hour)
	if at, _, _ := rec.NextWake(); !at.IsZero() {
		t.Fatalf("NextWake = %v, want none", at)
	}
	if len(job.calls) != 0 || job.asked.Load() != asked {
		t.Fatalf("ran %v, asked %d times after the check", job.calls, job.asked.Load()-asked)
	}
}

// The wake-up of a key the ledger tries again later is the ledger's time, not a quarter of an hour.
func TestLedgerKeyWaitingOnInputHasNoTimerButALaterOneKeepsTheLedgersTime(t *testing.T) {
	t.Parallel()
	// covers: A2
	job := ledgered(runner.LedgerLater)
	job.verdict.At = utc("2026-11-04T19:00:00Z")
	_, clk, rec := wakeSetup(job)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "2026-11-04T19:00:00Z", "retry")
	if len(job.calls) != 0 {
		t.Fatalf("ran %v", job.calls)
	}
}
