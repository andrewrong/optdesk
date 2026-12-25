package main

import (
	"errors"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// A retry of an item that was given up or confirmed without data reopens it, counting from zero, and runs it.
func TestRetryReopensFinishedItem(t *testing.T) {
	t.Parallel()
	// covers: A8
	for name, state := range map[string]workitem.State{
		"given up": workitem.StateGivenUp, "confirmed none": workitem.StateConfirmedNone,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWL(t, wlWithout(ivwKey, wlHole))
			key := workitem.Key{DatasetID: ivwData, SubjectKey: ivwKey, Day: wlHole}
			if _, err := w.items.Insert(t.Context(), []workitem.Item{{Key: key, State: state, Attempts: 4,
				FirstNoneAt: wlNow, LastNoneAt: wlNow}}); err != nil {
				t.Fatal(err)
			}
			w.history.fail = errors.New("source error")
			w.start(t)
			if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: jobIvHistory, Day: string(wlHole),
				Scope: retryScope, Subjects: []string{ivwKey}}); err != nil {
				t.Fatal(err)
			}
			w.turn(t)

			// the run fails once more: the count starts again, it is not the fifth failure.
			it := w.items.of(ivwData, ivwKey, wlHole)
			if it.State != workitem.StateRetry || it.Attempts != 1 || !it.FirstNoneAt.IsZero() {
				t.Fatalf("item %+v, asked %v", it, w.asked.all())
			}
		})
	}
}

// A retry of an item that waits for its next try runs now, and keeps its count of failures.
func TestRetryRunsWaitingItemNow(t *testing.T) {
	t.Parallel()
	// covers: A4
	w := newWL(t, wlWithout(ivwKey, wlHole))
	key := workitem.Key{DatasetID: ivwData, SubjectKey: ivwKey, Day: wlHole}
	if _, err := w.items.Insert(t.Context(), []workitem.Item{{Key: key, State: workitem.StateRetry, Attempts: 2,
		NextTryAt: wlNow.Add(4 * time.Hour)}}); err != nil {
		t.Fatal(err)
	}
	w.history.fail = errors.New("source error")
	w.start(t)
	if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: jobIvHistory, Day: string(wlHole),
		Scope: retryScope, Subjects: []string{ivwKey}}); err != nil {
		t.Fatal(err)
	}
	w.turn(t)

	// the third failure in a row.
	if it := w.items.of(ivwData, ivwKey, wlHole); it.Attempts != 3 {
		t.Fatalf("item %+v, asked %v", it, w.asked.all())
	}
}

// A retry of a computed item that was given up or confirmed without data reopens it, counting from zero, also when
// the figure still cannot be computed.
func TestRetryReopensFinishedComputedItem(t *testing.T) {
	t.Parallel()
	// covers: A8
	for name, state := range map[string]workitem.State{
		"given up": workitem.StateGivenUp, "confirmed none": workitem.StateConfirmedNone,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// S1 has no bar at all, so its volatility cannot be computed.
			w := newCW(t, func(subject string, _ contracts.Day) bool { return subject == "S1" })
			ask := cwKey(cwHv30, "S1")
			key := workitem.Key{DatasetID: ask.DatasetID, SubjectKey: ask.SubjectKey, Day: wlDay}
			if _, err := w.items.Insert(t.Context(), []workitem.Item{{Key: key, State: state, Attempts: 4,
				FirstNoneAt: wlNow, LastNoneAt: wlNow}}); err != nil {
				t.Fatal(err)
			}
			w.start(t)
			if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: cwJob, Day: string(wlDay),
				Scope: retryScope, Subjects: []string{ask.SubjectKey}}); err != nil {
				t.Fatal(err)
			}
			w.turn(t)

			// at most the one attempt of a pass after the reset.
			it := w.item(ask)
			if it.State == state || it.Attempts > 1 || !it.FirstNoneAt.IsZero() {
				t.Fatalf("item %+v", it)
			}
		})
	}
}
