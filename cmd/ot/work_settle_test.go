package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// wlReader is a job whose one figure reads the input key.
type wlReader struct {
	input contracts.ExpectedKey
	runs  *atomic.Int32
}

var wlFigure = contracts.ExpectedKey{DatasetID: "figure", SubjectKey: "x"}

func (wlReader) ID() string { return "reader" }

func (wlReader) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{wlFigure}, "reader-1", nil
}

func (r wlReader) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	r.runs.Add(1)
	return contracts.JobResult{Returned: 1, Usable: 1}
}

func (r wlReader) Inputs(contracts.ExpectedKey) []contracts.ExpectedKey {
	return []contracts.ExpectedKey{r.input}
}

// withReader adds the reader of the bars of subject to the running process.
func (w *bwWorld) withReader(t *testing.T, subject string) (*atomic.Int32, func() bool) {
	t.Helper()
	reader := wlReader{input: contracts.ExpectedKey{DatasetID: barsDataset, SubjectKey: subject}, runs: new(atomic.Int32)}
	jobs := []contracts.Job{w.jobs["bars_refresh"], w.jobs["fx_refresh"], reader}
	rec, bf := reconcile.NewReconciler(w.ledger, nil, jobshared.UnionCalendar(w.cal), w.clk, jobs, runner.WindowRule{}, nil)
	forcer, ok := bf.(runner.ForceBackfiller)
	if !ok {
		t.Fatal("the backfiller cannot force")
	}
	w.host.set(jobs, forcer)
	w.rec = rec
	woken, ok := rec.(interface{ Woken() bool })
	if !ok {
		t.Fatal("the reconciler cannot be woken")
	}
	return reader.runs, woken.Woken
}

// A bar the ledger gives up after its last failure releases the figure that waits for it.
func TestInputSettledWithoutValueReleasesWaiterOfAGivenUpBar(t *testing.T) {
	t.Parallel()
	lacking := fwSubject(fwConID)
	for name, skip := range map[string]func(string, contracts.Day) bool{
		"a day of a stock with history": wlWithout(lacking, fwDue),
		"the history of a new stock":    func(s string, _ contracts.Day) bool { return s == lacking },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// covers: A3
			w := newBW(t, skip)
			w.cal.last = fwDue
			w.source.down[w.symbol(lacking)] = true
			w.start(t)
			runs, woken := w.withReader(t, lacking)
			// The day is after the cursor, so the check looks at it.
			if err := w.ledger.SetCursor(t.Context(), store.Cursor{Day: "2026-12-22"}); err != nil {
				t.Fatal(err)
			}
			if err := w.rec.Reconcile(t.Context(), fwDue); err != nil {
				t.Fatal(err)
			}
			if runs.Load() != 0 {
				t.Fatal("the reader ran without its input")
			}
			w.turn(t)
			for _, wait := range []time.Duration{time.Hour, 4 * time.Hour, 24 * time.Hour} {
				w.later(t, wait)
			}
			key := contracts.ExpectedKey{DatasetID: barsDataset, SubjectKey: lacking}
			present, err := w.ledger.Present(t.Context(), fwDue)
			if err != nil {
				t.Fatal(err)
			}
			if present[key] != store.StatusNoValue || !woken() {
				t.Fatalf("given up bar marked %q, woken %v, want no value and a wake", present[key], woken())
			}
			if err := w.rec.Reconcile(t.Context(), fwDue); err != nil {
				t.Fatal(err)
			}
			if runs.Load() != 1 {
				t.Fatalf("the reader ran %d times after its input was given up, want 1", runs.Load())
			}
		})
	}
}

// A day the ledger confirms has no value without a new run releases its waiters too.
func TestInputSettledWithoutValueReleasesWaiterOfAConfirmedDay(t *testing.T) {
	t.Parallel()
	// covers: A3
	const day = contracts.Day("2026-12-22")
	lacking := fwSubject(fwConID)
	w := newBW(t, wlWithout(lacking, day))
	w.cal.last = fwDue
	w.start(t)
	key := contracts.ExpectedKey{DatasetID: barsDataset, SubjectKey: lacking}
	if err := w.ledger.PutExpected(t.Context(), day, "h", []contracts.ExpectedKey{key}); err != nil {
		t.Fatal(err)
	}
	now := w.clk.Now()
	item := workitem.Item{DatasetID: barsDataset, SubjectKey: lacking, Day: day, State: workitem.StateRetry,
		NextTryAt: now.Add(time.Hour), FirstNoneAt: now.Add(-48 * time.Hour), LastNoneAt: now.Add(-24 * time.Hour)}
	if _, err := w.items.Insert(t.Context(), []workitem.Item{item}); err != nil {
		t.Fatal(err)
	}
	w.turn(t)
	if got := w.items.of(barsDataset, lacking, day).State; got != workitem.StateConfirmedNone {
		t.Fatalf("item %q, want confirmed none", got)
	}
	present, err := w.ledger.Present(t.Context(), day)
	if err != nil {
		t.Fatal(err)
	}
	if present[key] != store.StatusNoValue {
		t.Fatalf("confirmed day marked %q, want no value", present[key])
	}
}
