package main

import (
	"testing"
	"time"
)

func TestFillPassRestartDoesNotAskEmptyDaysAgain(t *testing.T) {
	t.Parallel()
	// covers: A5
	w := newFW(t, false, fwKey)
	// Two holes with later values that the source has nothing for.
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-01", "2026-12-04")...)
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-09", "2026-12-11")...)
	w.store.seed(fwConID, "ibkr", fwDays("2026-12-16", fwDue)...)
	w.source.empty = true
	w.turn(t, 6)
	asked := len(w.requests())
	if asked == 0 {
		t.Fatal("no request before the restart")
	}

	w.clk.Advance(30 * time.Minute)
	w.restart(t)
	w.turn(t, 6)
	if got := w.requests(); len(got) != asked {
		t.Fatalf("requests %v, want only the %d of before the restart", got, asked)
	}
}
