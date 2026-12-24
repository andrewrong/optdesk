package sched

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store"
)

// memLedger is an in-memory store.OpsLedger.
type memLedger struct {
	store.OpsLedger
	mu      sync.Mutex
	hash    map[contracts.Day]string
	keys    map[contracts.Day][]contracts.ExpectedKey
	present map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus
	runs    map[contracts.Day]map[string]store.Run
	cursor  store.Cursor
}

func newMemLedger() *memLedger {
	return &memLedger{hash: map[contracts.Day]string{}, keys: map[contracts.Day][]contracts.ExpectedKey{},
		present: map[contracts.Day]map[contracts.ExpectedKey]store.PresentStatus{}, runs: map[contracts.Day]map[string]store.Run{}}
}

func (l *memLedger) PutExpected(_ context.Context, d contracts.Day, h string, k []contracts.ExpectedKey) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hash[d], l.keys[d] = h, k
	return nil
}

func (l *memLedger) Expected(_ context.Context, d contracts.Day) ([]contracts.ExpectedKey, string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.keys[d], l.hash[d], nil
}

func (l *memLedger) MarkPresent(_ context.Context, d contracts.Day, k contracts.ExpectedKey, s store.PresentStatus) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.present[d] == nil {
		l.present[d] = map[contracts.ExpectedKey]store.PresentStatus{}
	}
	l.present[d][k] = s
	return nil
}

func (l *memLedger) Present(_ context.Context, d contracts.Day) (map[contracts.ExpectedKey]store.PresentStatus, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maps.Clone(l.present[d]), nil
}

func (l *memLedger) PutWindow(context.Context, store.Window) error { return nil }

func (l *memLedger) Window(context.Context, string, contracts.Day) (store.Window, error) {
	return store.Window{}, noValueErr{}
}

func (l *memLedger) RecordRun(_ context.Context, r store.Run) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.runs[r.Day] == nil {
		l.runs[r.Day] = map[string]store.Run{}
	}
	l.runs[r.Day][r.ID] = r
	return nil
}

func (l *memLedger) Runs(_ context.Context, d contracts.Day) ([]store.Run, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Collect(maps.Values(l.runs[d])), nil
}

func (l *memLedger) SetCursor(_ context.Context, c store.Cursor) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cursor = c
	return nil
}

func (l *memLedger) Cursor(context.Context) (store.Cursor, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cursor, nil
}

func (l *memLedger) Acquire(_ context.Context, owner string, _ time.Duration) (store.Lease, error) {
	return store.Lease{Owner: owner}, nil
}

func (l *memLedger) Release(context.Context, store.Lease) error { return nil }

// realRec is the real reconciler as ot scheduler holds it, with no ReconcileDetached; its checks are emitted.
type realRec struct {
	runner.Reconciler
	ev events
}

func (r realRec) Reconcile(ctx context.Context, day contracts.Day) error {
	err := r.Reconciler.Reconcile(ctx, day)
	r.ev.emit("reconcile:" + string(day))
	return err
}

func (r realRec) NextWake() (time.Time, string, bool) { return r.Reconciler.(wakeAdviser).NextWake() }

func (r realRec) CheckSlot(ctx context.Context, day contracts.Day, ids []string, spawn runner.Spawn) error {
	err := r.Reconciler.(slotChecker).CheckSlot(ctx, day, ids, spawn)
	r.ev.emit("slot:" + string(day) + ":" + strings.Join(ids, ","))
	return err
}

// slotKeyJob plans one key per slot of its schedule, due at that slot, as spot_refresh does.
type slotKeyJob struct{ everyJob }

func (j slotKeyJob) Plan(_ context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	var keys []contracts.ExpectedKey
	for d := time.Duration(0); d <= 10*time.Minute; d += time.Minute {
		at := time.Time{}.Add(j.offset + d)
		keys = append(keys, contracts.ExpectedKey{DatasetID: "dsp", SubjectKey: at.Format("1504")})
	}
	return keys, string(day), nil
}

func (j slotKeyJob) KeyDueAt(day, subject string) (time.Time, bool) {
	at, err := time.Parse("2006-01-02 1504", day+" "+subject)
	return at, err == nil
}

func (j slotKeyJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	return contracts.JobResult{Returned: 1, Usable: 1}
}

// The real reconciler holds a key for each later slot; the slots of the job cover them, so no full check is due.
func TestTickerRepeatedSlotRunsSlotCheckWithDueKeys(t *testing.T) {
	t.Parallel()
	// covers: A2
	h, _ := wakeHarness(t)
	h.jobs = []contracts.Job{slotKeyJob{everyJob{tickerJob{id: "spot", offset: 14*time.Hour + 12*time.Minute}}}}
	rec, _ := reconcile.NewReconciler(newMemLedger(), nil, tickerCal(), h.clk, h.jobs, runner.WindowRule{CalendarID: "XNYS"}, nil)
	h.rec = realRec{Reconciler: rec, ev: h.ev}
	h.started()
	for i := range 3 {
		h.slot([]time.Duration{2 * time.Minute, time.Minute, time.Minute}[i], "slot:2025-11-26:spot")
	}
}
