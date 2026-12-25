package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// A request cut by a lost fence is not finished by the process that lost it: it stays running, and the console
// of the next holder of the fence ends it (Start).
func TestNoJobRunsWithoutFenceConsoleWritesNoEnd(t *testing.T) {
	// covers: A2
	t.Parallel()
	r := jcOne(t, "fred_series")
	ctx, cancel := context.WithCancelCause(t.Context())
	cancel(shared.ErrFenceLost)
	_, _ = r.host.ConsoleTurn(ctx, jcNever)
	if n := r.log.count("finish"); n != 0 {
		t.Fatalf("%d requests finished without the fence: %v", n, r.log.items)
	}
}

// losingQueue loses the fence right after a queue read.
type losingQueue struct {
	*jcQueue
	lose func()
}

func (q *losingQueue) Queued(ctx context.Context, limit int) ([]jobrequest.Row, error) {
	rows, err := q.jcQueue.Queued(ctx, limit)
	q.lose()
	return rows, err
}

// A withdrawn request found by a turn that loses the fence after its queue read is left queued for the next
// holder of the fence to end.
func TestNoJobRunsWithoutFenceConsoleEndsNoWithdrawn(t *testing.T) {
	// covers: A2
	t.Parallel()
	r := jcOne(t, "fred_series")
	r.q.rows[0].WithdrawnAt = r.fc.Now()
	r.add(2, "fred_series", jcDay, false).WithdrawnAt = r.fc.Now()
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	r.host.q = &losingQueue{jcQueue: r.q, lose: func() { cancel(shared.ErrFenceLost) }}
	_, _ = r.host.ConsoleTurn(ctx, jcNever)
	if n := r.log.count("finish"); n != 0 {
		t.Fatalf("%d requests finished without the fence: %v", n, r.log.items)
	}
}
