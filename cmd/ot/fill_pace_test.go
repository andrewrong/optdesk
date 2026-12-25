package main

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// The contract calls DGS10 daily; here its stored observations come every four weeks, the last on 11-27. The pass
// follows the stored interval, not the declared frequency.
func TestSeriesAskFollowsPastInterval(t *testing.T) {
	t.Parallel()
	// covers: A5
	const last = contracts.Day("2026-11-27")
	everyFourWeeks := func(t *testing.T, days ...contracts.Day) *swWorld {
		t.Helper()
		w := newSW(t, fredJob(t))
		w.seedSeries(t, func(id string, d contracts.Day) bool { return id == "DGS10" && !slices.Contains(days, d) })
		for _, d := range fwDays("2026-11-30", "2026-12-31") {
			w.source.lacks[d] = true // nothing new is published
		}
		row := fillprogress.Progress{DatasetID: swDataset, SubjectKey: "DGS10", StartDay: days[0], DoneThrough: last}
		if err := w.progress.Put(t.Context(), []fillprogress.Progress{row}); err != nil {
			t.Fatal(err)
		}
		return w
	}
	// wake runs one more pass an hour later.
	wake := func(t *testing.T, w *swWorld) {
		t.Helper()
		w.clk.Advance(time.Hour)
		w.host.fillPassOf().wakeAt(w.clk.Now())
		w.turn(t)
	}

	t.Run("not asked before the interval has passed, then at most twice a day", func(t *testing.T) {
		t.Parallel()
		w := everyFourWeeks(t, "2026-10-02", "2026-10-30", last)
		w.turn(t) // 12-24: 27 days after the last observation
		wake(t, w)
		if got := w.requests("fred_series"); len(got) != 0 {
			t.Fatalf("requests %v before the next observation is expected", got)
		}
		w.clk.Advance(22 * time.Hour) // 12-25 11:00
		for range 5 {
			wake(t, w)
		}
		if got := w.requests("fred_series"); len(got) != 2 {
			t.Fatalf("requests %v on 12-25, want two", got)
		}
		w.clk.Advance(24 * time.Hour)
		wake(t, w)
		if got := w.requests("fred_series"); len(got) != 3 {
			t.Fatalf("requests %v, want one more the next day", got)
		}
	})
	t.Run("fewer than three observations keep the old pace", func(t *testing.T) {
		t.Parallel()
		w := everyFourWeeks(t, "2026-10-30", last)
		w.turn(t)
		if got := w.requests("fred_series"); len(got) != 1 {
			t.Fatalf("requests %v, want one", got)
		}
	})
}
