package main

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

func TestFillPassSeriesHoleOneRequest(t *testing.T) {
	t.Parallel()
	// covers: A1
	// DGS10 is fetched for the run day only and DFF for 14 days: one request still has to fill a longer hole.
	for name, id := range map[string]string{"plain series": "DGS10", "windowed series": "DFF"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newSW(t, fredJob(t))
			w.seedSeries(t, func(s string, d contracts.Day) bool {
				return s == id && d >= "2026-09-07" && d <= "2026-10-16"
			})
			w.turn(t)

			if got, want := w.requests("fred_series"), []string{"fred_series 2026-10-16"}; !slices.Equal(got, want) {
				t.Fatalf("requests %v, want %v", got, want)
			}
			if got, want := w.store.days(id, "2026-09-01", "2026-10-30"), fwDays("2026-09-01", "2026-10-30"); !slices.Equal(got, want) {
				t.Fatalf("stored days %v, want %v", got, want)
			}
			if p := w.progress.of(swDataset, id); p.GapFrom != "" || p.DoneThrough < "2026-10-30" {
				t.Fatalf("progress %+v", p)
			}
		})
	}
}

func TestFillPassMonthlyNotYetPublished(t *testing.T) {
	t.Parallel()
	// covers: A2
	const id = "CPIAUCNS"
	w := newSW(t, fredJob(t))
	// On 12-24 the months up to September are past their publish lag; October is due from 12-31.
	w.seedSeries(t, func(s string, d contracts.Day) bool { return s == id && d >= "2026-10-01" })
	w.turn(t)
	if got := w.requests("fred_series"); len(got) != 0 {
		t.Fatalf("requests %v before October is due", got)
	}
	if p := w.progress.of(swDataset, id); p.DoneThrough != "2026-09-01" || p.GapFrom != "" {
		t.Fatalf("progress %+v", p)
	}

	w.clk.Advance(7 * 24 * time.Hour) // 12-31
	w.turn(t)
	if got, want := w.requests("fred_series"), []string{"fred_series 2026-10-01"}; !slices.Equal(got, want) {
		t.Fatalf("requests %v, want %v", got, want)
	}
}

// A holiday has no value at the source: it is passed after its empty answers and not asked for ever.
func TestFillPassSeriesDayTheSourceLacks(t *testing.T) {
	t.Parallel()
	const holiday = contracts.Day("2026-09-07")
	w := newSW(t, fredJob(t))
	w.source.lacks[holiday] = true
	w.seedSeries(t, func(s string, d contracts.Day) bool { return s == "DGS10" && d == holiday })
	for range 5 {
		w.turn(t)
		w.clk.Advance(24 * time.Hour)
	}
	p := w.progress.of(swDataset, "DGS10")
	if !slices.Equal(p.Skipped, []contracts.Day{holiday}) || p.GapFrom != "" {
		t.Fatalf("progress %+v, requests %v", p, w.requests("fred_series"))
	}
	asked := len(w.requests("fred_series"))
	w.turn(t)
	w.clk.Advance(24 * time.Hour)
	w.turn(t)
	if got := w.requests("fred_series"); len(got) != asked {
		t.Fatalf("still asked after the skip: %v", got)
	}
}

// August starts on a Saturday, when no job is planned: the request is for the Monday, which the run ledger may mark
// present for the series already.
func TestFillPassSeriesMonthOnAWeekend(t *testing.T) {
	t.Parallel()
	const id = "CPIAUCNS"
	for name, marked := range map[string]bool{"unmarked": false, "marked present": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newSW(t, fredJob(t))
			w.seedSeries(t, func(s string, d contracts.Day) bool { return s == id && d == "2026-08-01" })
			if marked {
				key := contracts.ExpectedKey{DatasetID: swDataset, SubjectKey: id}
				if err := w.ledger.MarkPresent(t.Context(), "2026-08-03", key, store.StatusPresent); err != nil {
					t.Fatal(err)
				}
			}
			w.turn(t)
			if got, want := w.requests("fred_series"), []string{"fred_series 2026-08-03"}; !slices.Equal(got, want) {
				t.Fatalf("requests %v, want %v", got, want)
			}
			if got := w.store.days(id, "2026-08-01", "2026-08-01"); len(got) != 1 {
				t.Fatalf("August not stored")
			}
			if p := w.progress.of(swDataset, id); p.GapFrom != "" || p.DoneThrough != "2026-09-01" {
				t.Fatalf("progress %+v", p)
			}
		})
	}
}
