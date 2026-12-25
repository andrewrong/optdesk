//go:build pg

package main

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/workitem"
	"github.com/andrewrong/optdesk/internal/store/workitempg"
)

// The computed items are kept on the real ledger: two restarts with unchanged data compute nothing and ask nothing.
func TestTwoRestartsComputeNothingOnRealDatabasePg(t *testing.T) {
	t.Parallel()
	// covers: A8
	name := pgtest.NewDatabase(t, []string{"ot_owner", "ot_ro_pages", "ot_runner"}, "0118_work_item.sql",
		"0122_work_item_input.sql")
	real, err := workitempg.Open(t.Context(), pgtest.ConnURL(t, name, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = real.Close() })
	w := newCW(t, nil)
	w.real = real
	w.boot(t)
	key := cwKey(cwHv30, "S1")
	it, found, err := real.Get(t.Context(), workitem.Key{DatasetID: key.DatasetID, SubjectKey: key.SubjectKey, Day: wlDay})
	if err != nil || !found || it.State != workitem.StateDone || it.InputHash == "" || it.FormulaVersion == 0 {
		t.Fatalf("item %+v, found %v, %v, want done with its input hash", it, found, err)
	}
	calls, requests := w.figs.calls(), len(w.queue.requests())

	for range 2 {
		w.clk.Advance(7 * time.Hour)
		w.boot(t)
		w.computeAll(t)
	}

	if got := w.figs.calls() - calls; got != 0 {
		t.Fatalf("computed %d times after the restarts", got)
	}
	if got := w.computeRequests(requests); len(got) != 0 {
		t.Fatalf("requests after the restarts: %v", got)
	}
}
