package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// A computed item that waits for an input: what brings it back, and what says its input is not to come.

const cwBand = "valuation.buy_band"

func valuationWorld(t *testing.T) *cwWorld {
	t.Helper()
	w := newCW(t, nil)
	// The source is down while the console starts, so nothing is known of the facts yet.
	w.facts = &cwFacts{down: true}
	w.boot(t)
	w.facts.down = false
	if it := w.item(cwKey(cwBand, "S1")); it.State != workitem.StatePending || !it.NextTryAt.Equal(waitingAt) {
		t.Fatalf("item %+v, want waiting for the facts", it)
	}
	return w
}

// pullFacts runs the fundamentals job for the issuer, then the console turns. The pull that failed at boot is due again
// an hour later.
func (w *cwWorld) pullFacts(t *testing.T) {
	t.Helper()
	w.clk.Advance(time.Hour)
	w.jobs[jobFundamentals].Run(t.Context(), wlDay,
		[]contracts.ExpectedKey{{DatasetID: "obs.fundamental_fact", SubjectKey: cwIssuer}})
	w.turn(t)
}

func TestFactsArrivingRunTheValuationItemsThatWait(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := valuationWorld(t)
	requests := len(w.queue.requests())
	w.facts.published = []contracts.FundamentalFact{{Concept: "Revenues", DocID: "d1", Value: "10",
		Filed: cwSerial("2026-02-01")}}

	w.pullFacts(t)

	if it := w.item(cwKey(cwBand, "S1")); it.State != workitem.StateDone {
		t.Fatalf("item %+v, want computed once the facts are there", it)
	}
	for _, line := range w.computeRequests(requests) {
		_, subjects, _ := strings.Cut(line, " ")
		if slices.ContainsFunc(strings.Split(subjects, ","), func(s string) bool { return !strings.HasPrefix(s, "valuation.") }) {
			t.Fatalf("asked %q, want the items that wait for the facts only", line)
		}
	}
}

func TestFactsConfirmedNoneSettleTheValuationItems(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := valuationWorld(t)
	w.facts.none = true

	w.pullFacts(t)

	rows, err := w.store.LatestReadings(t.Context(), cwBand, "underlying", "S1", wlDay, wlDay)
	if err != nil || len(rows) != 1 {
		t.Fatalf("readings %v, %v", rows, err)
	}
	if got := readingParam(rows[0], "input_state"); got != "absent" {
		t.Fatalf("input_state %q, want absent", got)
	}
}

// The SEC source answers a company without facts with an empty list and no error.
func TestEmptyFactsAnswerSettlesTheValuationItems(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := valuationWorld(t)

	w.pullFacts(t)

	rows, err := w.store.LatestReadings(t.Context(), cwBand, "underlying", "S1", wlDay, wlDay)
	if err != nil || len(rows) != 1 {
		t.Fatalf("readings %v, %v", rows, err)
	}
	if got := readingParam(rows[0], "input_state"); got != "absent" {
		t.Fatalf("input_state %q, want absent", got)
	}
}

// A cancelled run that brought nothing has confirmed nothing.
func TestCancelledFactsRunLeavesTheValuationItemsWaiting(t *testing.T) {
	t.Parallel()
	w := valuationWorld(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	w.jobs[jobFundamentals].Run(ctx, wlDay,
		[]contracts.ExpectedKey{{DatasetID: "obs.fundamental_fact", SubjectKey: cwIssuer}})
	w.turn(t)

	if it := w.item(cwKey(cwBand, "S1")); it.State != workitem.StatePending || !it.NextTryAt.Equal(waitingAt) {
		t.Fatalf("item %+v, want still waiting for the facts", it)
	}
}

// The bar is pulled after the gate has read its item and before the item of the figure is put to wait.
func TestInputArrivingWhileTheFigureRunsKeepsItsItemDue(t *testing.T) {
	t.Parallel()
	// covers: A3
	w := lackingS1(t)
	w.boot(t)
	key := cwKey(cwHv30, "S1")
	it := w.item(key)
	it.NextTryAt = w.clk.Now()
	if err := w.items.Update(t.Context(), []workitem.Item{it}); err != nil {
		t.Fatal(err)
	}
	w.feed["S1"] = map[contracts.Day]string{wlDay: "102"}
	bars := w.jobs[cwBars]
	w.items.onGetKey = workitem.Key{DatasetID: barsDataset, SubjectKey: "S1", Day: wlDay}
	w.items.onGet = func() {
		ctx := context.WithValue(t.Context(), manualRunKey{}, true)
		bars.Run(ctx, wlDay, []contracts.ExpectedKey{{DatasetID: barsDataset, SubjectKey: "S1"}})
	}

	w.compute(t, key)

	if it = w.item(key); it.NextTryAt.Equal(waitingAt) {
		t.Fatalf("item %+v, want due: its bar arrived during the run", it)
	}
}

// Bars the ledger has confirmed none are absent, whatever the old marks say.
func TestConfirmedNoneInputIsAbsentWithoutOldMarks(t *testing.T) {
	t.Parallel()
	// covers: A8
	w := lackingS1(t)
	old := &oldJudge{}
	w.marks = func(l store.OpsLedger) store.OpsLedger { old.OpsLedger = l; return old }
	w.gaps = old
	w.settle(t, workitem.Item{DatasetID: barsDataset, SubjectKey: "S1", Day: wlDay, State: workitem.StateConfirmedNone})

	w.boot(t)

	rows, err := w.store.LatestReadings(t.Context(), cwHv30, "underlying", "S1", wlDay, wlDay)
	if err != nil || len(rows) != 1 {
		t.Fatalf("readings %v, %v", rows, err)
	}
	if got := readingParam(rows[0], "input_state"); got != "absent" {
		t.Errorf("input_state %q, want absent", got)
	}
	if marks, gaps := old.reads(); marks != 0 || gaps != 0 {
		t.Errorf("read the marks %d times and the gap view %d times", marks, gaps)
	}
}

func readingParam(r contracts.ReadingRecord, name string) string {
	for _, p := range r.Parameters {
		if p.Param == name && p.ValueTag != nil {
			return *p.ValueTag
		}
	}
	return ""
}

// The production order: the facts are pulled in the morning, the figure is computed after the close of the same day.
func TestLedgerIsTheOnlyInputReadinessForFactsPulledBeforeTheFigure(t *testing.T) {
	t.Parallel()
	// covers: A1
	for name, c := range map[string]struct {
		facts  *cwFacts
		state  workitem.State
		absent string
	}{
		"empty answer": {&cwFacts{}, workitem.StateConfirmedNone, "absent"},
		"no value":     {&cwFacts{none: true}, workitem.StateConfirmedNone, "absent"},
		"facts": {&cwFacts{published: []contracts.FundamentalFact{{Concept: "Revenues", DocID: "d1", Value: "10",
			Filed: cwSerial("2026-02-01")}}}, workitem.StateDone, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newCW(t, nil)
			w.facts = c.facts
			w.start(t)

			w.pullFacts(t)
			w.compute(t, cwKey(cwBand, "S1"))

			if got := w.items.of("obs.fundamental_fact", cwIssuer, wlDay).State; got != c.state {
				t.Errorf("fact item %q, want %q", got, c.state)
			}
			if it := w.item(cwKey(cwBand, "S1")); it.State != workitem.StateDone || it.NextTryAt.Equal(waitingAt) {
				t.Fatalf("item %+v, want computed the same day", it)
			}
			rows, err := w.store.LatestReadings(t.Context(), cwBand, "underlying", "S1", wlDay, wlDay)
			if err != nil || len(rows) != 1 {
				t.Fatalf("readings %v, %v", rows, err)
			}
			if got := readingParam(rows[0], "input_state"); got != c.absent {
				t.Fatalf("input_state %q, want %q", got, c.absent)
			}
		})
	}
}

// The other order: the figure waits first, the conclusion of the facts wakes it.
func TestInputItemSettledRunsOnlyItsWaitersWhenTheFactsComeAfter(t *testing.T) {
	t.Parallel()
	w := valuationWorld(t)

	w.pullFacts(t)

	if got := w.items.of("obs.fundamental_fact", cwIssuer, wlDay).State; got != workitem.StateConfirmedNone {
		t.Errorf("fact item %q, want confirmed_none", got)
	}
	if it := w.item(cwKey(cwBand, "S1")); it.State != workitem.StateDone || it.NextTryAt.Equal(waitingAt) {
		t.Fatalf("item %+v, want woken and computed", it)
	}
}

// A failed pull has concluded nothing.
func TestFailedFactsRunConfirmsNothing(t *testing.T) {
	t.Parallel()
	w := valuationWorld(t)
	w.facts.down = true

	w.pullFacts(t)
	w.compute(t, cwKey(cwBand, "S1"))

	if got := w.items.of("obs.fundamental_fact", cwIssuer, wlDay).State; got != "" {
		t.Errorf("fact item %q, want none", got)
	}
	if it := w.item(cwKey(cwBand, "S1")); it.State != workitem.StatePending || !it.NextTryAt.Equal(waitingAt) {
		t.Fatalf("item %+v, want still waiting for the facts", it)
	}
}
