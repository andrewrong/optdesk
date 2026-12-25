package sched

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// countingLedger is memLedger that keeps the windows and counts the reads of the marks of a day.
type countingLedger struct {
	*memLedger
	windows sync.Map // dataset|day -> store.Window
	reads   atomic.Int32
}

func (l *countingLedger) Present(ctx context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	l.reads.Add(1)
	m, err := l.memLedger.Present(ctx, d)
	if m == nil {
		m = map[contracts.ExpectedKey]store.PresentStatus{}
	}
	return m, err
}

func (l *countingLedger) PutWindow(_ context.Context, w store.Window) error {
	l.windows.Store(w.DatasetID+"|"+string(w.Day), w)
	return nil
}

func (l *countingLedger) Window(_ context.Context, id string, d contracts.Day) (store.Window, error) {
	if w, ok := l.windows.Load(id + "|" + string(d)); ok {
		return w.(store.Window), nil
	}
	return store.Window{}, noValueErr{}
}

func (l *countingLedger) marked(d contracts.Day, k contracts.ExpectedKey) bool {
	m, _ := l.memLedger.Present(context.Background(), d)
	_, ok := m[k]
	return ok
}

var (
	figureKey = contracts.ExpectedKey{DatasetID: "readings", SubjectKey: "hv30"}
	barKey    = contracts.ExpectedKey{DatasetID: "bars", SubjectKey: "AAPL"}
)

type noData struct{}

func (noData) Error() string             { return "missing input" }
func (noData) Kind() contracts.ErrorKind { return contracts.Retryable }
func (noData) MissingInput() bool        { return true }

// figureJob reads barKey and ends for a missing input until ready is set. Its window closes two days late.
type figureJob struct {
	ready        *atomic.Bool
	plans, calls *atomic.Int32
}

func (figureJob) ID() string { return "figures" }
func (j figureJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	j.plans.Add(1)
	return []contracts.ExpectedKey{figureKey}, "h", nil
}
func (j figureJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	j.calls.Add(1)
	if !j.ready.Load() {
		return contracts.JobResult{Err: noData{}}
	}
	return contracts.JobResult{Returned: 1, Usable: 1}
}
func (figureJob) Rules() runner.JobRules {
	return runner.JobRules{Window: &runner.WindowRule{CalendarID: "XNYS", CloseOffset: 48 * time.Hour}}
}
func (figureJob) Inputs(contracts.ExpectedKey) []contracts.ExpectedKey {
	return []contracts.ExpectedKey{barKey}
}

// barsJob plans barKey, which it has no data of either, so it stays unmarked.
type barsJob struct{ figureJob }

func (barsJob) ID() string { return "bars" }
func (barsJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{barKey}, "b", nil
}
func (barsJob) Inputs(contracts.ExpectedKey) []contracts.ExpectedKey { return nil }

// waitingHarness is a ticker over the real reconciler with one key that waits for its input, which is not marked.
func waitingHarness(t *testing.T) (*harness, *countingLedger, figureJob) {
	t.Helper()
	h, _ := wakeHarness(t)
	led := &countingLedger{memLedger: newMemLedger()}
	led.cursor = store.Cursor{Day: "2025-11-25"}
	job := figureJob{ready: new(atomic.Bool), plans: new(atomic.Int32), calls: new(atomic.Int32)}
	bars := barsJob{job}
	h.rec = realRec{Reconciler: reconcile.New(led, tickerCal(), h.clk, []contracts.Job{bars, job}), ev: h.ev}
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26")
	return h, led, job
}

func TestIdleWakeReadsNothing(t *testing.T) {
	t.Parallel()
	// covers: A7
	h, led, job := waitingHarness(t)
	reads, plans := led.reads.Load(), job.plans.Load()
	for range 24 { // six hours of the ticker's own wake-ups
		h.quiet(15 * time.Minute)
	}
	if led.reads.Load() != reads || job.plans.Load() != plans {
		t.Fatalf("idle wake-ups read the marks %d times and planned %d times", led.reads.Load()-reads, job.plans.Load()-plans)
	}
}

func TestDailyFullCheckCatchesMissedWake(t *testing.T) {
	t.Parallel()
	// covers: A6
	h, led, job := waitingHarness(t)
	job.ready.Store(true) // the data arrives and nothing says so
	if err := led.MarkPresent(context.Background(), "2025-11-26", barKey, store.StatusPresent); err != nil {
		t.Fatal(err)
	}
	for range 23 {
		h.quiet(time.Hour)
	}
	h.check(time.Hour, "reconcile:2025-11-27")
	if !led.marked("2025-11-26", figureKey) {
		t.Fatal("the daily full check did not run the waiting key")
	}
}

// wakingRec is a reconciler that says that an input it waits for arrived.
type wakingRec struct {
	wakeRec
	woken *atomic.Bool
}

func (r wakingRec) Woken() bool { return r.woken.Swap(false) }

func TestTickerChecksWhenAnInputArrives(t *testing.T) {
	t.Parallel()
	// covers: A2
	h, buf := wakeHarness(t)
	woken := new(atomic.Bool)
	h.rec = wakingRec{fakeRec: h.rec.(*fakeRec), now: h.clk.Now, woken: woken}
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26")
	woken.Store(true)
	h.step(30 * time.Second)
	h.settle()
	if got := h.pending(); !slices.Contains(got, "reconcile:2025-11-26") {
		t.Fatalf("no check within 30 s of the arrival: %v", got)
	}
	h.logged(buf, "woken_by=input", "duration=", "planned_days=", "planned_jobs=")
}
