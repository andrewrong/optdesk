//go:build pg

package main

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/workitem"
	"github.com/andrewrong/optdesk/internal/store/workitempg"
)

// One gap goes from pending to done on the real ledger, and a restart after it asks for nothing.
func TestWorkLedgerGapOnRealDatabasePg(t *testing.T) {
	t.Parallel()
	// covers: A8
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner"}, "0118_work_item.sql",
		"0122_work_item_input.sql")
	real, err := workitempg.Open(t.Context(), pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = real.Close() })
	w := newWL(t, wlWithout(ivwKey, wlHole))
	w.real = real
	key := workitem.Key{DatasetID: ivwData, SubjectKey: ivwKey, Day: wlHole}

	if _, err := real.Insert(t.Context(), []workitem.Item{{Key: key, State: workitem.StatePending, NextTryAt: wlNow}}); err != nil {
		t.Fatal(err)
	}

	w.boot(t)

	it, found, err := real.Get(t.Context(), key)
	if err != nil || !found || it.State != workitem.StateDone {
		t.Fatalf("item %+v, found %v, %v, want done", it, found, err)
	}
	asked, requested := len(w.asked.all()), len(w.queue.requests())

	w.clk.Advance(7 * time.Hour)
	w.boot(t)

	if got := w.asked.all()[asked:]; len(got) != 0 {
		t.Fatalf("the sources were asked again after the restart: %v", got)
	}
	if got := w.requestLines(requested); len(got) != 0 {
		t.Fatalf("requests after the restart: %v", got)
	}
}

// The page role lists the given-up and confirmed-none items, and a retry reopens each on the real ledger.
func TestRetryReopensFinishedItemsOnRealDatabasePg(t *testing.T) {
	t.Parallel()
	// covers: A8
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner"}, "0118_work_item.sql",
		"0122_work_item_input.sql")
	real, err := workitempg.Open(t.Context(), pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = real.Close() })
	pages, err := openWorkReader(t.Context(), pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pages.Close() })
	for _, state := range []workitem.State{workitem.StateGivenUp, workitem.StateConfirmedNone} {
		w := newWL(t, wlWithout(ivwKey, wlHole))
		w.real = real
		w.history.fail = errors.New("source error")
		key := workitem.Key{DatasetID: ivwData, SubjectKey: ivwKey, Day: wlHole}
		item := workitem.Item{Key: key, State: state, Attempts: 4, FirstNoneAt: wlNow, LastNoneAt: wlNow}
		if _, err := real.Insert(t.Context(), []workitem.Item{item}); err != nil {
			t.Fatal(err)
		}
		if err := real.Update(t.Context(), []workitem.Item{item}); err != nil {
			t.Fatal(err)
		}
		listed, err := pages.Unfinished(t.Context(), wlHole)
		if err != nil || !slices.ContainsFunc(listed, func(it workitem.Item) bool { return it.Key == key && it.State == state }) {
			t.Fatalf("%s: listed %+v, %v", state, listed, err)
		}
		w.start(t)
		if _, err := w.queue.Enqueue(t.Context(), jobrequest.Request{JobID: jobIvHistory, Day: string(wlHole),
			Scope: retryScope, Subjects: []string{ivwKey}}); err != nil {
			t.Fatal(err)
		}
		w.turn(t)

		it, found, err := real.Get(t.Context(), key)
		if err != nil || !found || it.State != workitem.StateRetry || it.Attempts != 1 || !it.FirstNoneAt.IsZero() {
			t.Fatalf("%s: item %+v, found %v, %v", state, it, found, err)
		}
	}
}
