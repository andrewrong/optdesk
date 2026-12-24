package main

import (
	"log/slog"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// collected plans day and marks every key of it present, as the ledger of a day that was collected has it.
func (w *fwWorld) collected(t *testing.T, ledger *opsMem, day contracts.Day) {
	t.Helper()
	_, bf, _ := w.host.current()
	planner, ok := bf.(runner.DayPlanner)
	if !ok {
		t.Fatal("the backfiller cannot plan a day")
	}
	if err := planner.PlanDay(t.Context(), day); err != nil {
		t.Fatal(err)
	}
	keys, _, err := ledger.Expected(t.Context(), day)
	if err != nil || len(keys) == 0 {
		t.Fatalf("plan of %s: %d keys, %v", day, len(keys), err)
	}
	for _, k := range keys {
		if err := ledger.MarkPresent(t.Context(), day, k, store.StatusPresent); err != nil {
			t.Fatal(err)
		}
	}
}

// realPresence puts the real backfiller behind the world's console: the ledger's marks, overridden by the store's gaps
// where the contracts of the bars and rates expect the key. The pass gets its sets from the same contracts, cut to
// subject. It returns the ledger.
func (w *fwWorld) realPresence(t *testing.T, dataset, subject string) *opsMem {
	t.Helper()
	cal := jobshared.UnionCalendar(fwCalendar{})
	watch := []jobs.WatchEntry{{Issuer: fwKey, Market: "US",
		Contract: broker.Contract{SecType: "STK", Symbol: "S0", Exchange: "SMART", Currency: "USD", ConID: fwConID}}}
	cs, ids, err := catchUpContractCalendars(t.Context(), slog.New(slog.DiscardHandler), cal, watch)
	if err != nil {
		t.Fatal(err)
	}
	var sets []fillSet
	for _, set := range fillSets(cs, ids) {
		if set.dataset == dataset && slices.Contains(set.subjects, subject) {
			set.subjects = []string{subject}
			sets = append(sets, set)
		}
	}
	ledger := newOpsMem(fwDue)
	current, _, _ := w.host.current()
	_, bf := reconcile.NewReconciler(ledger, nil, cal, w.clk, current, runner.WindowRule{}, nil)
	reconcile.WithGapReader(bf, reconcile.ContractGaps{Contracts: cs, Store: w.store})
	w.host = newConsoleHost(w.queue, &jcLog{}, ledger, w.clk, slog.New(slog.DiscardHandler), w.queue, nil)
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(current, forcer)
	w.host.setFillPass(newFillPass(w.progress, w.store, cal, sets))
	return ledger
}

// A day lost before the contracts start is only known to be missing by the store: the ledger still marks it present.
func TestFillPassRefillsLostRangeMarkedPresent(t *testing.T) {
	t.Parallel()
	// covers: A5
	const lost = contracts.Day("2026-10-16")
	for name, c := range map[string]struct{ dataset, subject, job string }{
		"bars": {barsDataset, fwKey, "bars_refresh"},
		"fx":   {fxDataset, "USDJPY", "fx_refresh"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newFW(t, false, c.subject)
			ledger := w.realPresence(t, c.dataset, c.subject)
			kept := append(fwDays("2026-09-01", "2026-10-09"), fwDays("2026-10-19", fwDue)...)
			if c.dataset == fxDataset {
				w.store.seedRates(kept...)
			} else {
				w.store.seed(fwConID, "ibkr", kept...)
			}
			w.setDone(c.dataset, c.subject, "2026-09-01", fwDue)
			w.collected(t, ledger, lost)

			if err := w.host.auditFill(t.Context(), w.host.fillPassOf(), c.dataset); err != nil {
				t.Fatal(err)
			}
			w.turn(t, 1)
			if got, want := w.requests(), []string{c.job + " " + string(lost)}; !slices.Equal(got, want) {
				t.Fatalf("requests %v, want %v", got, want)
			}
			w.turn(t, 1)

			if p := w.progress.of(c.dataset, c.subject); p.DoneThrough != fwDue || p.GapFrom != "" {
				t.Fatalf("progress %+v, request %+v", p, w.queue.requests()[0])
			}
		})
	}
}
