package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// cwOfBars are the figures of a stock that depend on its daily bars.
var cwOfBars = []string{
	"market.hv30_own", "market.rv120", "market.rv20", "market.rv60", "market.vol_edge", "market.vol_forecast",
	"market.vol_forecast_err",
}

// cwSince are the figures written from the n-th reading on, sorted.
func cwSince(w *cwWorld, n int) []string {
	out := w.store.written()[n:]
	slices.Sort(out)
	return slices.Compact(out)
}

func cwFigures(subject string, day contracts.Day) []string {
	var out []string
	for _, name := range cwOfBars {
		out = append(out, name+"|"+subject+" "+string(day))
	}
	slices.Sort(out)
	return out
}

// fetch runs bars_refresh by hand for the stock, which stores price for wlDay.
func (w *cwWorld) fetch(t *testing.T, subject, price string) {
	t.Helper()
	w.feed[subject] = map[contracts.Day]string{wlDay: price}
	w.jobs[cwBars].Run(context.WithValue(t.Context(), manualRunKey{}, true), wlDay,
		[]contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: subject}})
}

func TestLateBarRecomputesOnlyDependents(t *testing.T) {
	t.Parallel()
	// covers: A2
	w := newCW(t, func(s string, d contracts.Day) bool { return s == "S1" && d == wlDay })
	w.boot(t)
	wrote, requests := len(w.store.written()), len(w.queue.requests())

	// The source has the bar now: the pass asks bars_refresh for it, then compute_figures for what reads it.
	w.feed["S1"] = map[contracts.Day]string{wlDay: "103"}
	w.clk.Advance(5 * time.Hour)
	w.turn(t)

	if got, want := cwSince(w, wrote), cwFigures("S1", wlDay); !slices.Equal(got, want) {
		t.Fatalf("recomputed %v, want %v", got, want)
	}
	var want []string
	for _, name := range cwOfBars {
		want = append(want, name+"|underlying|S1")
	}
	slices.Sort(want)
	got := w.computeRequests(requests)
	if len(got) != 1 || got[0] != string(wlDay)+" "+joined(want) {
		t.Fatalf("requests %v, want one for %v", got, want)
	}
}

func TestSameValueWriteTriggersNothing(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := newCW(t, nil)
	w.boot(t)
	stored := w.store.bars[1][wlDay]
	calls, requests := w.figs.calls(), len(w.queue.requests())

	w.fetch(t, "S1", stored)
	w.turn(t)

	if got := w.figs.calls() - calls; got != 0 {
		t.Fatalf("computed %d times for the same value", got)
	}
	if got := w.computeRequests(requests); len(got) != 0 {
		t.Fatalf("requests for the same value: %v", got)
	}

	// Another value of the same day is a change.
	wrote := len(w.store.written())
	w.fetch(t, "S1", "103")
	w.turn(t)

	if got, want := cwSince(w, wrote), cwFigures("S1", wlDay); !slices.Equal(got, want) {
		t.Fatalf("recomputed %v, want %v", got, want)
	}
}

func TestLateBarRecomputesOnlyDependentsOfEveryLateDay(t *testing.T) {
	t.Parallel()
	// covers: A2
	late := []contracts.Day{"2026-12-21", "2026-12-22"}
	w := newCW(t, func(s string, d contracts.Day) bool { return s == "S1" && slices.Contains(late, d) })
	w.boot(t)
	// The runs of those days ended without the bar of S1.
	for _, day := range late {
		key := contracts.ExpectedKey{DatasetID: barsDataset, SubjectKey: "S1"}
		if err := w.ledger.MarkPresent(t.Context(), day, key, store.StatusNoValue); err != nil {
			t.Fatal(err)
		}
	}
	wrote := len(w.store.written())

	// One run brings both days; neither has items yet.
	w.feed["S1"] = map[contracts.Day]string{late[0]: "103", late[1]: "104"}
	w.jobs[cwBars].Run(context.WithValue(t.Context(), manualRunKey{}, true), wlDay,
		[]contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: "S1"}})
	w.turn(t)

	got := cwSince(w, wrote)
	for _, day := range late {
		for _, figure := range cwFigures("S1", day) {
			if !slices.Contains(got, figure) {
				t.Errorf("%s not computed", figure)
			}
		}
	}
}
