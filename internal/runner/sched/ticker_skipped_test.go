package sched

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// dayOps is an in-memory store.OpsLedger that keeps each day apart.
type dayOps struct {
	store.OpsLedger
	mu      sync.Mutex
	cursor  contracts.Day
	hash    map[contracts.Day]string
	keys    map[contracts.Day][]contracts.ExpectedKey
	present map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus
	windows map[string]store.Window
	runs    map[contracts.Day][]store.Run
}

func newDayOps(cursor contracts.Day) *dayOps {
	return &dayOps{cursor: cursor, hash: map[contracts.Day]string{}, keys: map[contracts.Day][]contracts.ExpectedKey{},
		present: map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus{},
		windows: map[string]store.Window{}, runs: map[contracts.Day][]store.Run{}}
}

func (o *dayOps) PutExpected(_ context.Context, d contracts.Day, h string, k []contracts.ExpectedKey) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.hash[d], o.keys[d] = h, k
	return nil
}

func (o *dayOps) Expected(_ context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.keys[d], o.hash[d], nil
}

func (o *dayOps) MarkPresent(_ context.Context, d contracts.Day, k contracts.ExpectedKey, s store.PresentStatus) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.present[d] == nil {
		o.present[d] = map[contracts.ExpectedKey]store.PresentStatus{}
	}
	o.present[d][k] = s
	return nil
}

func (o *dayOps) Present(_ context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return maps.Clone(o.present[d]), nil
}

func (o *dayOps) PutWindow(_ context.Context, w store.Window) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.windows[w.DatasetID+"|"+string(w.Day)] = w
	return nil
}

func (o *dayOps) Window(_ context.Context, id string, d contracts.Day) (store.Window, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if w, ok := o.windows[id+"|"+string(d)]; ok {
		return w, nil
	}
	return store.Window{}, noValueErr{}
}

func (o *dayOps) RecordRun(_ context.Context, r store.Run) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if i := slices.IndexFunc(o.runs[r.Day], func(x store.Run) bool { return x.ID == r.ID }); i >= 0 {
		o.runs[r.Day][i] = r
		return nil
	}
	o.runs[r.Day] = append(o.runs[r.Day], r)
	return nil
}

func (o *dayOps) Runs(_ context.Context, d contracts.Day) ([]store.Run, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.runs[d]), nil
}

func (o *dayOps) SetCursor(_ context.Context, c store.Cursor) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.cursor = c.Day
	return nil
}

func (o *dayOps) Cursor(context.Context) (store.Cursor, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return store.Cursor{Day: o.cursor}, nil
}

func (o *dayOps) Acquire(_ context.Context, owner string, _ time.Duration) (store.Lease, error) {
	return store.Lease{Owner: owner}, nil
}

func (o *dayOps) Release(context.Context, store.Lease) error { return nil }

// failingDayJob plans one key a day; the run of the day bad fails retryably.
type failingDayJob struct{ bad contracts.Day }

func (failingDayJob) ID() string { return "daily" }

func (failingDayJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{gapKey}, "plan", nil
}

func (j failingDayJob) Run(_ context.Context, d contracts.Day, _ []contracts.ExpectedKey) contracts.JobResult {
	if d == j.bad {
		return contracts.JobResult{Err: retryableErr{}}
	}
	return contracts.JobResult{Returned: 1, Usable: 1}
}

type retryableErr struct{}

func (retryableErr) Error() string             { return "down" }
func (retryableErr) Kind() contracts.ErrorKind { return contracts.Retryable }

// onlyReconcile is the reconciler as cmd/ot gives it to the ticker: with no ReconcileDetached.
type onlyReconcile struct{ runner.Reconciler }

func synced(events []string) []string {
	return slices.DeleteFunc(events, func(e string) bool { return e != "sync:2025-11-24" && e != "sync:2025-11-25" && e != "sync:2025-11-26" })
}

func TestTickerNoSyncForSkippedDay(t *testing.T) {
	t.Parallel()
	// covers: A6
	h, buf := wakeHarness(t)
	ops := newDayOps("2025-11-21")
	job := failingDayJob{bad: "2025-11-24"}
	h.jobs = []contracts.Job{job}
	h.gaps = &fakeGaps{ev: h.ev}
	rec := onlyReconcile{reconcile.NewWithRule(ops, tickerCal(), h.clk, h.jobs, runner.WindowRule{CloseOffset: 100 * time.Hour})}
	h.s = New(h.fence, h.led, ops, tickerCal(), h.clk, rec, h.gaps, h.jobs, nil, h.exe)
	h.s.(*ticker).log = slog.New(slog.NewTextHandler(buf, nil))
	go func() { _ = h.s.Run(t.Context()) }()

	first := synced(append(h.until("sync:2025-11-26"), "sync:2025-11-26"))
	if want := []string{"sync:2025-11-24", "sync:2025-11-25", "sync:2025-11-26"}; !slices.Equal(first, want) {
		t.Fatalf("first check synced %v, want %v", first, want)
	}
	h.settle()
	h.pending()
	h.step(10 * time.Minute)
	second := synced(append(h.until("sync:2025-11-26"), "sync:2025-11-26"))
	if want := []string{"sync:2025-11-24", "sync:2025-11-26"}; !slices.Equal(second, want) {
		t.Fatalf("second check synced %v, want %v", second, want)
	}
	h.settle()
	h.logged(buf, "check done", "days_checked=3", "days_skipped=0")
	h.logged(buf, "check done", "days_checked=2", "days_skipped=1")
}
