package reconcile

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// emptyThenUsable is a dependent that answers no rows on its first usableAt-1 calls and one usable row after.
type emptyThenUsable struct {
	depJob
	usableAt int
	mu       sync.Mutex
	n        int
}

func (j *emptyThenUsable) Run(_ context.Context, _ contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.n++
	j.calls = append(j.calls, keys...)
	if j.n >= j.usableAt {
		return contracts.JobResult{Returned: 1, Usable: 1}
	}
	return contracts.JobResult{}
}

func runsOfKey(led *fakeLedger, k contracts.ExpectedKey) []store.Run {
	led.mu.Lock()
	defer led.mu.Unlock()
	var out []store.Run
	for _, r := range led.runs[dueDay] {
		if r.Key == k {
			out = append(out, r)
		}
	}
	return out
}

func TestEmptyMarkedDependentRerunsWhenUpstreamOk(t *testing.T) {
	t.Parallel()
	led, up, d := rerunSetup(map[contracts.ExpectedKey]int{keyB: 1})
	e := &emptyThenUsable{depJob: d, usableAt: 2}
	rec := dueRec(led, "2026-11-05T20:55:00Z", up, e)
	reconcileN(t, rec, 1)
	if r := rowOf(t, led, dueDay, keyC); r.ReasonCode != reasonUpstreamPartial {
		t.Fatalf("row %+v, want upstream_missing kept on the empty run", r)
	}
	reconcileN(t, rec, 1)
	runs := runsOfKey(led, keyC)
	if len(e.calls) != 2 || len(runs) != 2 || runs[0].ReasonCode != reasonUpstreamPartial || runs[1].ReasonCode != "" {
		t.Fatalf("calls %d runs %+v, want a marked run then an unmarked one", len(e.calls), runs)
	}
	reconcileN(t, rec, 3)
	if len(e.calls) != 2 {
		t.Fatalf("dep calls %d, want 2", len(e.calls))
	}
}

func TestEmptyMarkedDependentSecondEmptyRunIsNotRepeated(t *testing.T) {
	t.Parallel()
	led, up, d := rerunSetup(map[contracts.ExpectedKey]int{keyB: 1})
	e := &emptyThenUsable{depJob: d, usableAt: 100}
	rec := dueRec(led, "2026-11-05T20:55:00Z", up, e)
	reconcileN(t, rec, 2)
	runs := runsOfKey(led, keyC)
	if len(runs) != 2 || runs[1].ReasonCode != reasonEmptyBeforeClose {
		t.Fatalf("runs %+v, want the second run empty_before_close", runs)
	}
	reconcileN(t, rec, 1) // upstream end is past; only the six hour gap may run it again
	if len(e.calls) != 2 {
		t.Fatalf("dep calls %d, want 2", len(e.calls))
	}
}

func TestEmptyMarkedDependentNotRerunByFailedUpstream(t *testing.T) {
	t.Parallel()
	led, up, d := rerunSetup(map[contracts.ExpectedKey]int{keyB: 100})
	e := &emptyThenUsable{depJob: d, usableAt: 2}
	rec := dueRec(led, "2026-11-05T20:55:00Z", up, e)
	reconcileN(t, rec, 3)
	if len(e.calls) != 1 {
		t.Fatalf("dep calls %d, want 1 while the upstream is not ok", len(e.calls))
	}
	if r := rowOf(t, led, dueDay, keyC); r.ReasonCode != reasonUpstreamPartial {
		t.Fatalf("row %+v, want upstream_missing", r)
	}
}

// loseLock wraps the job locks of a reconciler. Once armed, the first holder of the lock of job id keeps it
// until some other asker has found it held: a trigger of the dependent then loses the lock to the dependent's own
// turn in every run, not by the luck of the scheduler.
type loseLock struct {
	runner.JobLocks
	id    string
	armed atomic.Bool
	first sync.Once
	lost  chan struct{}
	seen  sync.Once
}

func newLoseLock(id string) *loseLock {
	return &loseLock{JobLocks: shared.NewJobLocks(), id: id, lost: make(chan struct{})}
}

func (l *loseLock) TryLock(id string) (func(), bool) {
	unlock, ok := l.JobLocks.TryLock(id)
	if id != l.id || !l.armed.Load() {
		return unlock, ok
	}
	if !ok {
		l.seen.Do(func() { close(l.lost) })
		return unlock, ok
	}
	held := unlock
	l.first.Do(func() {
		held = func() {
			<-l.lost
			unlock()
		}
	})
	return held, ok
}

// emptyMarkedSecondRun runs the scenario of the second empty run: the first turn marks the dependent, the second
// finds it empty again. With forced, the trigger of the second turn loses the dependent's lock.
func emptyMarkedSecondRun(t *testing.T, forced bool) []store.Run {
	t.Helper()
	led, up, d := rerunSetup(map[contracts.ExpectedKey]int{keyB: 1})
	e := &emptyThenUsable{depJob: d, usableAt: 100}
	rec := dueRec(led, "2026-11-05T20:55:00Z", up, e)
	locks := newLoseLock("dep")
	WithJobLocks(rec, locks)
	reconcileN(t, rec, 1)
	locks.armed.Store(forced)
	reconcileN(t, rec, 1)
	return runsOfKey(led, keyC)
}

// A trigger of the dependent that lost the lock to the dependent's own turn must still be honoured when that turn
// ends: the second empty run is recorded as empty_before_close.
func TestEmptyMarkedDependentSecondEmptyRunRecorded(t *testing.T) {
	t.Parallel()
	// covers: A1
	runs := emptyMarkedSecondRun(t, true)
	if len(runs) != 2 || runs[1].ReasonCode != reasonEmptyBeforeClose {
		t.Fatalf("runs %+v, want the second run empty_before_close", runs)
	}
}

// Whichever way the lock goes, the decision for the empty-marked dependent is the same.
func TestEmptyMarkedDependentDecisionSameOnBothStores(t *testing.T) {
	t.Parallel()
	// covers: A3
	a, b := emptyMarkedSecondRun(t, false), emptyMarkedSecondRun(t, true)
	if len(a) != 2 || len(b) != 2 || a[1].ReasonCode != reasonEmptyBeforeClose || b[1].ReasonCode != a[1].ReasonCode {
		t.Fatalf("decided %+v and %+v, want the same second empty_before_close run", a, b)
	}
}

// An input_unfillable verdict never hides an empty-marked dependent row: its second empty run is recorded with
// its own reason, not an inherited unfillable one, and the row is not left out.
func TestInputUnfillableDoesNotFilterEmptyMarkedDependent(t *testing.T) {
	t.Parallel()
	// covers: A2
	runs := emptyMarkedSecondRun(t, true)
	if len(runs) != 2 || inheritedUnfillable(runs[1].ReasonCode) || runs[1].ReasonCode != reasonEmptyBeforeClose {
		t.Fatalf("runs %+v, want a second empty_before_close run that is not filtered", runs)
	}
}
