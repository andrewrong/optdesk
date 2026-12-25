package reconcile

import (
	"context"
	"slices"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// missingInput is the error of a run whose input data is not there (contracts.MissingInputError).
type missingInput struct{}

func (missingInput) Error() string             { return "missing input" }
func (missingInput) Kind() contracts.ErrorKind { return contracts.Retryable }
func (missingInput) MissingInput() bool        { return true }

type openGaps struct{ keys []contracts.ExpectedKey }

func (g openGaps) KeyStates(context.Context, contracts.Day) (map[contracts.ExpectedKey]shared.KeyState, error) {
	out := map[contracts.ExpectedKey]shared.KeyState{}
	for _, k := range g.keys {
		out[k] = shared.KeyOpen
	}
	return out, nil
}

// reader is a counted job "id" whose key reads the input key.
func reader(id string, key, input contracts.ExpectedKey) (inputReader, *int) {
	j := inputReader{fakeJob: &fakeJob{id: id, keys: []contracts.ExpectedKey{key}}, closeAfter: 24 * 3600e9,
		in: map[contracts.ExpectedKey][]contracts.ExpectedKey{key: {input}}}
	return j, new(int)
}

// wantNoPeriodicPass makes a full check of jobs and then asks that nothing looks at the day before its window closes,
// and that waiting runs no more.
func wantNoPeriodicPass(t *testing.T, led *spyLedger, waiting *fakeJob, jobs ...contracts.Job) {
	t.Helper()
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, jobs...)
	at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	wantWake(t, at, why, "2026-11-05T21:00:00Z", "window_close")
	calls := len(waiting.calls)
	for _, later := range []string{"2026-11-04T18:15:00Z", "2026-11-04T23:59:00Z"} {
		walk := targetedAt(t, rec, clk, bfDay, later)
		if days := walk.Days(); len(days) != 0 {
			t.Fatalf("days checked at %s = %v, want none", later, days)
		}
	}
	if len(waiting.calls) != calls {
		t.Fatalf("the waiting job ran again: %v", waiting.calls)
	}
}

func TestWaitingOnInputCausesNoPeriodicPass(t *testing.T) {
	t.Parallel()
	t.Run("a run that ended for a missing input and declares no input", func(t *testing.T) {
		t.Parallel()
		// covers: A1
		job := orderedJob{fakeJob: &fakeJob{id: "series", keys: []contracts.ExpectedKey{keyA},
			results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: missingInput{}}}}, closeAfter: 24 * 3600e9}
		wantNoPeriodicPass(t, bfSetup("2026-11-03"), job.fakeJob, job)
	})
	t.Run("a key whose input is not marked", func(t *testing.T) {
		t.Parallel()
		// covers: A1
		bars := orderedJob{fakeJob: &fakeJob{id: "bars", keys: []contracts.ExpectedKey{keyA},
			results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Permanent}}}},
			closeAfter: 24 * 3600e9}
		figures, _ := reader("figures", keyC, keyA)
		wantNoPeriodicPass(t, bfSetup("2026-11-03"), figures.fakeJob, bars, figures)
	})
	t.Run("a closed key that the store still holds open", func(t *testing.T) {
		t.Parallel()
		// covers: A1
		job := orderedJob{fakeJob: &fakeJob{id: "series", keys: []contracts.ExpectedKey{keyA},
			results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Permanent}}}},
			closeAfter: 24 * 3600e9}
		led := bfSetup("2026-11-03")
		clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
		rec := forceRec(led, clk, job)
		WithGapReader(rec, openGaps{keys: []contracts.ExpectedKey{keyA}})
		passAt(t, rec, clk, "2026-11-04T18:00:00Z")
		targetedAt(t, rec, clk, bfDay, "2026-11-05T21:00:00Z")
		if at, why, _ := rec.NextWake(); !at.IsZero() {
			t.Fatalf("NextWake = %v %q after the key closed, want none", at, why)
		}
		marks := led.marks.Load()
		walk := targetedAt(t, rec, clk, bfDay, "2026-11-05T21:15:00Z")
		if days := walk.Days(); len(days) != 0 || led.marks.Load() != marks || !slices.Equal(job.calls, []contracts.ExpectedKey{keyA}) {
			t.Fatalf("days %v, marks %d->%d, calls %v", days, marks, led.marks.Load(), job.calls)
		}
	})
}

// recovering is a job whose run also fills a key of another job (TakeRecovered).
type recovering struct {
	orderedJob
	fills []contracts.ExpectedKey
}

func (j recovering) TakeRecovered() map[contracts.Day][]contracts.ExpectedKey {
	if len(j.calls) < 2 {
		return nil
	}
	return map[contracts.Day][]contracts.ExpectedKey{bfDay: j.fills}
}

func TestInputArrivalWakesOnlyDependents(t *testing.T) {
	t.Parallel()
	// covers: A2
	const day = 24 * 3600e9
	keyF := contracts.ExpectedKey{DatasetID: "filler", SubjectKey: "x"}
	keyQ := contracts.ExpectedKey{DatasetID: "quiet", SubjectKey: "q"}
	permanent := contracts.JobResult{Err: kindErr{kind: contracts.Permanent}}
	// bars' key never retries by itself; filler's second run stores it on the way.
	bars := orderedJob{fakeJob: &fakeJob{id: "bars", keys: []contracts.ExpectedKey{keyA},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyA: permanent}}, closeAfter: day}
	quiet := orderedJob{fakeJob: &fakeJob{id: "quiet", keys: []contracts.ExpectedKey{keyQ},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyQ: permanent}}, closeAfter: day}
	filler := recovering{fakeJob: &fakeJob{id: "filler", keys: []contracts.ExpectedKey{keyF},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyF: {Err: kindErr{kind: contracts.Retryable}}}}, closeAfter: day,
		fills: []contracts.ExpectedKey{keyA}}
	figures, _ := reader("figures", keyC, keyA)
	other, _ := reader("other", keyOther, keyQ)
	counted := countedJob{orderedJob: quiet, plans: new(int)}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, bars, counted, filler, figures, other)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	if len(figures.calls)+len(other.calls) != 0 {
		t.Fatalf("readers ran without their input: %v %v", figures.calls, other.calls)
	}
	filler.results, *counted.plans = nil, 0
	targetedAt(t, rec, clk, bfDay, "2026-11-04T18:15:00Z")
	if got := led.present[bfDay][keyC]; got != store.StatusPresent {
		t.Fatalf("the reader's key = %q in the round its input arrived, want present", got)
	}
	if len(other.calls) != 0 || *counted.plans != 0 {
		t.Fatalf("unrelated jobs touched: other ran %v, quiet planned %d times", other.calls, *counted.plans)
	}
}

func TestInputSettledWithoutValueReleasesWaiter(t *testing.T) {
	t.Parallel()
	// covers: A3
	bars := orderedJob{fakeJob: &fakeJob{id: "bars", keys: []contracts.ExpectedKey{keyA},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Retryable}}}},
		closeAfter: 24 * 3600e9}
	figures, _ := reader("figures", keyC, keyA)
	figures.results = map[contracts.ExpectedKey]contracts.JobResult{keyC: {Err: missingInput{}}}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, bars, figures)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	bars.results[keyA] = contracts.JobResult{Err: kindErr{kind: contracts.NoValue}}
	// what a figure answers when its input is confirmed absent
	figures.results[keyC] = contracts.JobResult{Err: kindErr{kind: contracts.NoValue}}
	targetedAt(t, rec, clk, bfDay, "2026-11-04T18:15:00Z")
	if len(figures.calls) != 1 {
		t.Fatalf("the waiting job ran %d times after its input settled, want 1", len(figures.calls))
	}
	if got := led.present[bfDay][keyC]; got != store.StatusNoValue {
		t.Fatalf("the waiter's key = %q, want no_value", got)
	}
	walk := targetedAt(t, rec, clk, bfDay, "2026-11-04T19:00:00Z")
	if days := walk.Days(); len(days) != 0 || len(figures.calls) != 1 {
		t.Fatalf("still waiting: days %v, calls %v", days, figures.calls)
	}
}

func TestDueRetryPlansOnlyThatItem(t *testing.T) {
	t.Parallel()
	// covers: A4
	const day = 24 * 3600e9
	job := func(id string, key contracts.ExpectedKey, after ...string) countedJob {
		return countedJob{plans: new(int),
			fakeJob: &fakeJob{id: id, keys: []contracts.ExpectedKey{key}}, after: after, closeAfter: day}
	}
	base := job("base", keyA)
	item := job("item", keyB, "base")
	item.results = map[contracts.ExpectedKey]contracts.JobResult{keyB: {Err: kindErr{kind: contracts.Retryable}}}
	downstream := job("downstream", keyC, "item")
	other := job("other", keyOther)
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, base, item, downstream, other)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	*base.plans, *item.plans, *downstream.plans, *other.plans = 0, 0, 0, 0
	targetedAt(t, rec, clk, bfDay, "2026-11-04T18:15:00Z")
	if *item.plans == 0 || *downstream.plans == 0 {
		t.Fatalf("item planned %d, downstream %d times, want both", *item.plans, *downstream.plans)
	}
	if *base.plans != 0 || *other.plans != 0 {
		t.Fatalf("upstream planned %d, unrelated %d times, want none", *base.plans, *other.plans)
	}
}

func TestPassPlansJobDayOnce(t *testing.T) {
	t.Parallel()
	// covers: A5
	job := countedJob{plans: new(int), fakeJob: &fakeJob{id: "failing", keys: []contracts.ExpectedKey{keyA},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Retryable}}}}, closeAfter: 24 * 3600e9}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, job)
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	if *job.plans != 1 {
		t.Fatalf("the full check planned the day %d times, want once", *job.plans)
	}
	*job.plans = 0
	targetedAt(t, rec, clk, bfDay, "2026-11-04T18:15:00Z")
	if *job.plans != 1 {
		t.Fatalf("the targeted check planned the day %d times, want once", *job.plans)
	}
}
