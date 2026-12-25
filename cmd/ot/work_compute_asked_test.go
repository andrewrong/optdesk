package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// cwPoster is the queue with a hook before each request; a hook that returns an outcome other than 0 answers for it.
type cwPoster struct {
	*fwQueue
	hook func(jobrequest.Request) jobrequest.EnqueueOutcome
}

func (p cwPoster) Enqueue(ctx context.Context, r jobrequest.Request) (jobrequest.Enqueued, error) {
	if out := p.hook(r); out != 0 {
		return jobrequest.Enqueued{Outcome: out}, nil
	}
	return p.fwQueue.Enqueue(ctx, r)
}

// due sets the item of a computed figure back to pending, due now.
func (w *cwWorld) due(t *testing.T, key contracts.ExpectedKey, day contracts.Day) {
	t.Helper()
	it := w.items.of(key.DatasetID, key.SubjectKey, day)
	stored := it.State != ""
	it.Key = workitem.Key{DatasetID: key.DatasetID, SubjectKey: key.SubjectKey, Day: day}
	it.State, it.Attempts, it.NextTryAt = workitem.StatePending, 0, w.clk.Now()
	write := w.items.Update
	if !stored {
		write = func(ctx context.Context, items []workitem.Item) error {
			_, err := w.items.Insert(ctx, items)
			return err
		}
	}
	if err := write(t.Context(), []workitem.Item{it}); err != nil {
		t.Fatal(err)
	}
}

// pass makes the pass of the ledger due and runs it, without running the requests.
func (w *cwWorld) pass(t *testing.T) {
	t.Helper()
	w.host.workOf().wakeAt(w.clk.Now())
	w.host.workTurn(t.Context())
}

func TestQueuedRequestCountsAsAskedWhenOthersAreLeft(t *testing.T) {
	t.Parallel()
	w := newCW(t, nil)
	w.boot(t)
	const older = contracts.Day("2026-12-23")
	key := cwKey(cwHv30, "S1")
	w.due(t, key, older)
	w.due(t, key, wlDay)
	w.host.post = cwPoster{w.queue, func(r jobrequest.Request) jobrequest.EnqueueOutcome {
		if r.JobID == cwJob && r.Day == string(older) {
			return jobrequest.EnqueueBusy
		}
		return 0
	}}

	w.pass(t)

	if it := w.item(key); it.State != workitem.StateRetry || it.Attempts != 1 {
		t.Errorf("queued item %+v, want one attempt", it)
	}
	if it := w.items.of(key.DatasetID, key.SubjectKey, older); it.State != workitem.StatePending || it.Attempts != 0 {
		t.Errorf("item left %+v, want pending without an attempt", it)
	}
}

func TestRunEndedBeforeTheMarkKeepsItsItem(t *testing.T) {
	t.Parallel()
	w := newCW(t, nil)
	w.boot(t)
	key := cwKey(cwHv30, "S1")
	w.due(t, key, wlDay)
	// The request is run before the pass has counted it.
	w.host.post = cwPoster{w.queue, func(r jobrequest.Request) jobrequest.EnqueueOutcome {
		if r.JobID == cwJob {
			w.compute(t, key)
		}
		return 0
	}}

	w.pass(t)

	if it := w.item(key); it.State != workitem.StateDone || it.InputHash == "" {
		t.Fatalf("item %+v, want done with its hash", it)
	}
}
