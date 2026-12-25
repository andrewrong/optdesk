//go:build pg

package main

import (
	"testing"
	"time"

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
