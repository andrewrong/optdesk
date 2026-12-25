package main

import (
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

func TestRestartComputesNothingWhenUnchanged(t *testing.T) {
	t.Parallel()
	// covers: A1
	w := newCW(t, nil)
	w.boot(t)
	// A close is taken back: the computed missing answers yield to the stored ok ones, which keep the older hash.
	w.store.setBar(1, wlDay, "")
	w.computeAll(t)

	w.clk.Advance(time.Hour)
	calls, requests := w.figs.calls(), len(w.queue.requests())
	w.boot(t)
	w.computeAll(t)

	if got := w.figs.calls() - calls; got != 0 {
		t.Fatalf("computed %d times after the restart", got)
	}
	if got := w.computeRequests(requests); len(got) != 0 {
		t.Fatalf("requests after the restart: %v", got)
	}
}

func TestTakeoverStoresHashWithoutCompute(t *testing.T) {
	t.Parallel()
	// covers: A4
	old := newCW(t, nil)
	old.boot(t)

	// The readings were stored before the ledger: their hashes are of an older form.
	w := newCW(t, nil)
	for key, days := range old.store.readings {
		w.store.readings[key] = map[contracts.Day]contracts.ReadingRecord{}
		for d, r := range days {
			if r.State == "ok" {
				r.RowsSha256 = "older"
			}
			w.store.readings[key][d] = r
		}
	}
	w.boot(t)
	w.computeAll(t)

	if got := w.figs.calls(); got != 0 {
		t.Fatalf("computed %d times on the first start", got)
	}
	if got := w.store.written(); len(got) != 0 {
		t.Fatalf("readings written: %v", got)
	}
	it := w.item(cwKey(cwHv30, "S1"))
	if it.State != workitem.StateDone || it.InputHash == "" || it.FormulaVersion == 0 {
		t.Fatalf("item %+v, want done with the hash of its inputs", it)
	}
}

func TestGateBlocksRepeatedCompute(t *testing.T) {
	t.Parallel()
	// covers: A5
	w := newCW(t, nil)
	w.boot(t)
	calls, before := w.figs.calls(), len(w.log.String())

	w.compute(t, cwKey(cwHv30, "S1"))

	if got := w.figs.calls() - calls; got != 0 {
		t.Fatalf("computed %d times for the same input", got)
	}
	log := w.log.String()[before:]
	if !strings.Contains(log, "level=WARN") || !strings.Contains(log, "same input") ||
		!strings.Contains(log, "market.hv30_own|underlying|S1") {
		t.Fatalf("no warning of the blocked compute: %q", log)
	}
}
