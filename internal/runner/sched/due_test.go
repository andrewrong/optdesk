package sched

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// idleDue is a ledger with nothing due.
type idleDue struct{ runs, audits atomic.Int32 }

func (*idleDue) NextDue() time.Time             { return time.Time{} }
func (d *idleDue) RunDue(context.Context) error { d.runs.Add(1); return nil }
func (d *idleDue) Audit(context.Context) error  { d.audits.Add(1); return nil }
func (*idleDue) ByLedger() bool                 { return true }

// ledgerRec is a reconciler with a ledger.
type ledgerRec struct {
	*fakeRec
	*idleDue
}

// queueRec is a ledger reconciler with a request queue that says when something was posted.
type queueRec struct {
	ledgerRec
	claims *atomic.Int32
	posted chan struct{}
}

func (r queueRec) ClaimConsole(context.Context) ([]runner.ConsoleRun, error) {
	r.claims.Add(1)
	return nil, nil
}

func (r queueRec) WaitRequest(ctx context.Context) error {
	select {
	case <-r.posted:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (queueRec) RequestWaiting() bool { return false }

// covers: A3
func TestIdleSchedulerOnlyRunsDueQueryAndClaimsAPostedRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	due := &idleDue{}
	rec := queueRec{ledgerRec: ledgerRec{h.rec.(*fakeRec), due}, claims: &atomic.Int32{},
		posted: make(chan struct{}, 1)}
	h.s = New(h.fence, h.led, h.ops, tickerCal(), h.clk, rec, nil, nil, nil, h.exe)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	rec.posted <- struct{}{}
	go func() { _ = h.s.Run(ctx) }()
	h.until("put")
	for range 2 {
		h.step(30 * time.Second)
		waitTick(h.s, h.clk.Now())
		h.settle()
	}
	for rec.claims.Load() == 0 {
		runtime.Gosched()
	}
	if n := rec.claims.Load(); n != 1 {
		t.Fatalf("reads of the request queue = %d, want the one the posted request asked for", n)
	}
}

// covers: A3
func TestIdleSchedulerOnlyRunsDueQuery(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.jobs = []contracts.Job{tickerJob{id: "a", offset: 8 * time.Hour}} // no start within the six hours
	due := &idleDue{}
	rec := queueRec{ledgerRec: ledgerRec{h.rec.(*fakeRec), due}, claims: &atomic.Int32{},
		posted: make(chan struct{}, 1)}
	h.s = New(h.fence, h.led, h.ops, tickerCal(), h.clk, rec, nil, h.jobs, nil, h.exe)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = h.s.Run(ctx) }()
	h.until("put")

	for range 6 * 60 * 2 { // six hours in steps of the loop's ceiling
		h.step(30 * time.Second)
		waitTick(h.s, h.clk.Now())
		h.settle()
	}

	if n := h.rec.(*fakeRec).count(); n != 0 {
		t.Errorf("Reconcile calls = %d, want none", n)
	}
	if n := rec.claims.Load(); n != 0 {
		t.Errorf("reads of the request queue = %d, want none", n)
	}
	if n := h.ops.cursors.Load(); n != 0 {
		t.Errorf("cursor reads = %d, want none", n)
	}
	// One query at the start and one for each of the six hours.
	if n := due.runs.Load(); n != 7 {
		t.Errorf("due queries = %d, want 7", n)
	}
	if n := due.audits.Load(); n != 0 {
		t.Errorf("audits = %d, want none within the day", n)
	}
}

// brokerBack is a reconciler whose probe of a left-out job passes.
type brokerBack struct{ ledgerRec }

func (brokerBack) Probe(context.Context, string) string { return "" }

// A job paused for the broker is probed within a minute as before, and what waited for it is asked for at once.
func TestPausedJobIsBackWithinAMinute(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.jobs = []contracts.Job{tickerJob{id: "a", offset: 8 * time.Hour}}
	due := &idleDue{}
	h.s = New(h.fence, h.led, h.ops, tickerCal(), h.clk, brokerBack{ledgerRec{h.rec.(*fakeRec), due}}, nil, h.jobs,
		map[string]string{"a": pausedReason}, h.exe)
	WithPausedReason(h.s, pausedReason)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { _ = h.s.Run(ctx) }()
	h.until("put")
	for range 2 {
		h.step(30 * time.Second)
		waitTick(h.s, h.clk.Now())
		h.settle()
	}
	if n := due.runs.Load(); n != 2 {
		t.Fatalf("due queries = %d, want the one at the start and one when the job came back", n)
	}
}
