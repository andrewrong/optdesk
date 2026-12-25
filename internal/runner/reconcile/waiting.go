package reconcile

import (
	"context"
	"maps"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// A missing key that only its input data can move on has no retry time (waitEntry with a zero at): the key runner
// and the reconciler share an inputBoard that remembers which keys wait and which were marked since.

type dayKey struct {
	day contracts.Day
	key contracts.ExpectedKey
}

// inputBoard is what a key runner and its reconciler know about the waiting keys. It lives with the process: after a
// restart the first check runs each waiting key once and learns it again. The methods of a nil board do nothing.
type inputBoard struct {
	mu sync.Mutex
	// missing holds the keys whose last run ended, or was not started, for a missing input.
	missing map[dayKey]bool
	// watched are the input keys the reconciler waits for, arrived those marked since it last looked.
	watched, arrived map[dayKey]bool
	// grown are the days whose runs stored data since they were last planned: a job may plan new keys there.
	grown map[contracts.Day]bool
	// kept and keptGrown are what a failed check had taken: the next check takes them too, but they wake none, or
	// a check that keeps failing would be repeated without a pause.
	kept      map[dayKey]bool
	keptGrown map[contracts.Day]bool
	// held counts the backfills that run: their marks wake nobody before they end.
	held int
}

// mark records that key of day was marked, as present or as having no value.
func (b *inputBoard) mark(day contracts.Day, key contracts.ExpectedKey) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.arrived == nil {
		b.arrived = map[dayKey]bool{}
	}
	b.arrived[dayKey{day, key}] = true
}

// watch replaces the input keys that are waited for.
func (b *inputBoard) watch(keys map[dayKey]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.watched = keys
}

// take returns the keys marked since the last take and those a failed check gave back.
func (b *inputBoard) take() map[dayKey]bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.arrived
	if out == nil {
		out = b.kept
	} else {
		maps.Copy(out, b.kept)
	}
	b.arrived, b.kept = nil, nil
	return out
}

// giveBack returns to the board what a check took and did not get through.
func (b *inputBoard) giveBack(arrived map[dayKey]bool, grown map[contracts.Day]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(arrived) > 0 {
		if b.kept == nil {
			b.kept = map[dayKey]bool{}
		}
		maps.Copy(b.kept, arrived)
	}
	if len(grown) > 0 {
		if b.keptGrown == nil {
			b.keptGrown = map[contracts.Day]bool{}
		}
		maps.Copy(b.keptGrown, grown)
	}
}

// relevant reports whether a key that is waited for was marked and no backfill is running.
func (b *inputBoard) relevant() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.held > 0 {
		return false
	}
	for k := range b.arrived {
		if b.watched[k] {
			return true
		}
	}
	return false
}

// hasArrived reports whether key of day was marked since the last take.
func (b *inputBoard) hasArrived(day contracts.Day, key contracts.ExpectedKey) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.arrived[dayKey{day, key}]
}

// replan records that runs stored data of day.
func (b *inputBoard) replan(day contracts.Day) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.grown == nil {
		b.grown = map[contracts.Day]bool{}
	}
	b.grown[day] = true
}

// planned forgets that day is to be planned again.
func (b *inputBoard) planned(day contracts.Day) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.grown, day)
	delete(b.keptGrown, day)
}

// takeGrown returns the days a failed check gave back and, with woken, the days to plan again since the last take.
func (b *inputBoard) takeGrown(woken bool) map[contracts.Day]bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.keptGrown
	b.keptGrown = nil
	if !woken {
		return out
	}
	if out == nil {
		out = b.grown
	} else {
		maps.Copy(out, b.grown)
	}
	b.grown = nil
	return out
}

// hasGrown reports whether a day is to be planned again and no backfill is running.
func (b *inputBoard) hasGrown() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.held == 0 && len(b.grown) > 0
}

// hold silences the board until the returned func is called.
func (b *inputBoard) hold() (release func()) {
	b.mu.Lock()
	b.held++
	b.mu.Unlock()
	return func() {
		b.mu.Lock()
		b.held--
		b.mu.Unlock()
	}
}

// noteRun records the finished run of a key: the attempt ledger, and whether it lacked its input data.
func (k *keyRunner) noteRun(ctx context.Context, day contracts.Day, key contracts.ExpectedKey, rec store.Run) {
	k.board().setMissing(day, key, rec.MissingInput)
	k.recordAttempt(ctx, day, key, rec)
}

// markKey marks key and tells the board.
func (k *keyRunner) markKey(ctx context.Context, day contracts.Day, key contracts.ExpectedKey, status store.PresentStatus) error {
	if err := k.ops.MarkPresent(ctx, day, key, status); err != nil {
		return err
	}
	k.board().mark(day, key)
	return nil
}

// Woken reports whether, since the last check, an input that a key waits for was marked or runs stored data of a
// day: the scheduler then asks for a targeted check.
func (r *reconciler) Woken() bool { return r.board.relevant() || r.board.hasGrown() }

// inputsOf are the input keys of k that the plan of the day has.
func inputsOf(p plan, job contracts.Job, k contracts.ExpectedKey) []contracts.ExpectedKey {
	d, ok := job.(inputDeclarer)
	if !ok {
		return nil
	}
	var out []contracts.ExpectedKey
	for _, in := range d.Inputs(k) {
		if containsKey(p.keys, in) {
			out = append(out, in)
		}
	}
	return out
}

// selection is what a targeted check runs of each job: the keys named, or every key when the set is nil.
type selection map[string]map[contracts.ExpectedKey]bool

func (s selection) add(job string, key contracts.ExpectedKey) {
	keys, ok := s[job]
	if ok && keys == nil {
		return
	}
	if keys == nil {
		keys = map[contracts.ExpectedKey]bool{}
		s[job] = keys
	}
	keys[key] = true
}

func (s selection) has(job string, key contracts.ExpectedKey) bool {
	keys, ok := s[job]
	return ok && (keys == nil || keys[key])
}

// boards is a side table (the key runner is built before the reconciler), like gatewayChecks.
var boards sync.Map // *keyRunner -> *inputBoard

// boardOf is the board of a key runner built by this package, a new one for any other.
func boardOf(kr any) *inputBoard {
	k, ok := kr.(*keyRunner)
	if !ok {
		return &inputBoard{}
	}
	v, _ := boards.LoadOrStore(k, &inputBoard{})
	return v.(*inputBoard)
}

// board is the board of the key runner, nil when no reconciler was built with it.
func (k *keyRunner) board() *inputBoard {
	v, ok := boards.Load(k)
	if !ok {
		return nil
	}
	return v.(*inputBoard)
}

func (b *inputBoard) setMissing(day contracts.Day, key contracts.ExpectedKey, missing bool) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !missing {
		delete(b.missing, dayKey{day, key})
		return
	}
	if b.missing == nil {
		b.missing = map[dayKey]bool{}
	}
	b.missing[dayKey{day, key}] = true
}

func (b *inputBoard) isMissing(day contracts.Day, key contracts.ExpectedKey) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.missing[dayKey{day, key}]
}
