package main

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Days stored without a value because the source answered with a placeholder are no gap: the work ledger asks
// nothing for them.
func TestFillPassIVFloorDaysAreNotAsked(t *testing.T) {
	t.Parallel()
	// covers: A3
	readings := &ivwStore{rows: map[contracts.Day]contracts.ReadingRecord{}}
	readings.seed(fwDays("2026-09-01", "2026-09-04")...)
	readings.seed(fwDays("2026-10-19", fwDue)...)
	floor := fwDays("2026-09-07", "2026-10-16")
	build := ivJob(t, readings)
	w := newSW(t, func(w *swWorld) []contracts.Job {
		jobs := build(w)
		ok := w.store.more
		w.store.more = func(dataset string, from, to completeness.ObservationDay) []completeness.Stored {
			out := ok(dataset, from, to)
			for _, d := range floor {
				if od := completeness.ObservationDay(d); dataset == "readings.iv_ibkr.no_value" && od >= from && od <= to {
					out = append(out, completeness.Stored{Key: completeness.Key{Dataset: dataset, Subject: ivwKey, Day: od},
						Status: completeness.StatusOK, Value: "no_value"})
				}
			}
			return out
		}
		return jobs
	})
	w.turn(t)

	if got := w.requests("iv_history"); len(got) != 0 {
		t.Fatalf("requests %v, want none", got)
	}
	if it := w.items.of(ivwData, ivwKey, floor[0]); it.State != "" {
		t.Fatalf("an item of a day answered without a value: %+v", it)
	}
}
