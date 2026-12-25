package main

import (
	"errors"
	"testing"
	"time"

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
