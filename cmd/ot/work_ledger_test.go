package main

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

func TestRestartAsksNothingWhenComplete(t *testing.T) {
	t.Parallel()
	// covers: A1
	w := newWL(t, nil)
	w.boot(t)
	asked, requested := len(w.asked.all()), len(w.queue.requests())

	w.clk.Advance(7 * time.Hour) // past the wait of an empty answer of the runner
	w.boot(t)

	if got := w.asked.all()[asked:]; len(got) != 0 {
		t.Fatalf("the sources were asked again after the restart: %v", got)
	}
	if got := w.requestLines(requested); len(got) != 0 {
		t.Fatalf("requests after the restart: %v", got)
	}
}

func TestOneMissingItemAsksOne(t *testing.T) {
	t.Parallel()
	// covers: A2
	const hole = contracts.Day("2026-10-16")
	tests := map[string]struct{ job, dataset, subject string }{
		"a series":     {jobFredSeries, swDataset, "DGS10"},
		"a volatility": {jobIvHistory, ivwData, ivwKey},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWL(t, func(s string, d contracts.Day) bool { return s == tc.subject && d == hole })
			w.start(t)
			w.turn(t)

			want := []string{tc.job + " " + string(hole) + " " + tc.subject}
			if got := w.requestLines(0); !slices.Equal(got, want) {
				t.Fatalf("requests %v, want %v", got, want)
			}
			if got := w.asked.all(); len(got) != 1 {
				t.Fatalf("the sources were asked %v, want once", got)
			}
			if it := w.items.of(tc.dataset, tc.subject, hole); it.State != workitem.StateDone {
				t.Fatalf("item %+v, want done", it)
			}
		})
	}
}
