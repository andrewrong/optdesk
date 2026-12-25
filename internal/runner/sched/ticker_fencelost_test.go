package sched

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// finishFence closes the fence of h under a worker that does not return and returns what Run gives. It moves the
// clock through the drain and kill graces. Not for work that returns: the clock could pass both graces before
// that work was scheduled, and Run would then report it frozen.
func finishFence(h *harness, done <-chan error) error {
	close(h.fence.lost)
	for {
		select {
		case err := <-done:
			return err
		default:
			h.clk.Advance(time.Second)
			runtime.Gosched()
		}
	}
}

func TestLostFenceCancelsWorkerAsLostFence(t *testing.T) {
	// covers: A2
	t.Parallel()
	h := newHarness(t)
	rec := &causeRec{ev: h.ev, cause: make(chan error, 1)}
	h.rec, h.stuck = rec, true
	_, done := h.run()
	h.until("reconcile:2025-11-26")
	close(h.fence.lost)
	// The clock stands still: the work is cancelled at once, not after a grace.
	if err := <-done; !errors.Is(err, ErrFenceLost) {
		t.Fatalf("Run = %v", err)
	}
	if cause := <-rec.cause; !errors.Is(cause, shared.ErrFenceLost) {
		t.Fatalf("cause = %v, want the lost fence", cause)
	}
}

// deafRec does not return when its context ends.
type deafRec struct {
	ev      events
	release chan struct{}
}

func (r *deafRec) Reconcile(_ context.Context, day contracts.Day) error {
	r.ev.emit("reconcile:" + string(day))
	<-r.release
	return nil
}

// Work that will not stop could write after another scheduler has the fence: only the end of the process
// stops it, so this is not an ErrFenceLost to reconnect from.
func TestLostFenceWithDeafWorkIsFrozen(t *testing.T) {
	// covers: A2
	t.Parallel()
	h := newHarness(t)
	rec := &deafRec{ev: h.ev, release: make(chan struct{})}
	t.Cleanup(func() { close(rec.release) })
	h.rec, h.stuck = rec, true
	_, done := h.run()
	h.until("reconcile:2025-11-26")
	if err := finishFence(h, done); !errors.Is(err, ErrLoopFrozen) {
		t.Fatalf("Run = %v, want ErrLoopFrozen", err)
	}
}
