package main

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// A mark of the run ledger is no answer for the work ledger: a day without a value and without an item is asked for.
func TestMarkedNoValueBarIsAskedByTheLedger(t *testing.T) {
	t.Parallel()
	const day = contracts.Day("2026-12-16")
	confirmed, lacking := fwSubject(fwConID), fwSubject(fwConID+1)
	w := newBW(t, func(s string, d contracts.Day) bool { return d == day && (s == confirmed || s == lacking) })
	key := contracts.ExpectedKey{DatasetID: barsDataset, SubjectKey: confirmed}
	if err := w.ledger.MarkPresent(t.Context(), day, key, store.StatusNoValue); err != nil {
		t.Fatal(err)
	}
	if err := w.ledger.RecordRun(t.Context(), store.Run{ID: "r1", Day: day, Key: key, Status: store.RunDone}); err != nil {
		t.Fatal(err)
	}
	w.start(t)
	w.turn(t)

	if got, want := w.requestLines(), []string{"bars_refresh " + string(day) + " " + confirmed + "," + lacking}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
}

// A rate hole longer than the job reaches back is asked for in pieces.
func TestLongRateHoleIsCutIntoPieces(t *testing.T) {
	t.Parallel()
	w := newBW(t, func(s string, d contracts.Day) bool { return s == "USDJPY" && d >= "2026-11-25" && d <= "2026-12-22" })
	w.start(t)
	w.turn(t)

	if n := len(w.requestLines()); n < 2 || n > 3 {
		t.Fatalf("requests %v", w.requestLines())
	}
	for _, d := range fwDays(bwStart, fwDue) {
		if _, ok := w.store.rates[d]; !ok {
			t.Fatalf("rate of %s still missing after %v", d, w.requestLines())
		}
	}
}
