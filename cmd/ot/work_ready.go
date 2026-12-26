package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: whether an input is there has one answer (inputReady), and a computed item
// whose input is not there waits without a time until that input settles.

// waitingAt is the next time of a computed item that waits for an input: no time.
var waitingAt = farFuture

// inputReady reports whether the input of day is there. An input the ledger holds an item of is there when the item is
// done or confirmed to have none, or is one of settled. One without an item is there when its data table has a value.
// The tables of other datasets (the company facts) are read by the job itself, which says when it waits.
func (l *workLedger) inputReady(ctx context.Context, day contracts.Day, in contracts.ExpectedKey,
	settled map[workitem.Key]bool,
) (bool, error) {
	key := workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey, Day: day}
	if settled[key] {
		return true, nil
	}
	it, found, err := l.items.Get(ctx, key)
	if err != nil {
		return false, fmt.Errorf("read the work item: %w", err)
	}
	if found {
		return inputSettled(it), nil
	}
	view := in.DatasetID
	switch view {
	case barsDataset, fxDataset:
	default:
		return true, nil
	}
	values, err := l.read.valued(ctx, workSet{dataset: view}, day, day)
	if err != nil {
		return false, err
	}
	_, has := slices.BinarySearch(values[in.SubjectKey], day)
	return has, nil
}

// inputSettled says the ledger has ended the item with all there is to have.
func inputSettled(it workitem.Item) bool {
	return it.State == workitem.StateDone || it.State == workitem.StateConfirmedNone
}

// gatesReady reports whether every input that holds back key is there.
func (l *workLedger) gatesReady(ctx context.Context, job contracts.Job, day contracts.Day, key contracts.ExpectedKey,
	settled map[workitem.Key]bool,
) (bool, error) {
	for _, in := range gatesOf(job, key) {
		ready, err := l.inputReady(ctx, day, in, settled)
		if err != nil || !ready {
			return false, err
		}
	}
	return true, nil
}

// mark is taken before an input is judged: park compares what changed after it. The caller does not hold mu.
func (l *workLedger) mark() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.seq
}

// noteMoved records that the input has settled. The caller holds mu.
func (l *workLedger) noteMoved(input workitem.Key) {
	if l.moved == nil {
		l.moved = map[workitem.Key]uint64{}
	}
	l.seq++
	l.moved[input] = l.seq
}

// noteReopened records that the computed item was set back to pending. The caller holds mu.
func (l *workLedger) noteReopened(item workitem.Key) {
	if l.reopened == nil {
		l.reopened = map[workitem.Key]uint64{}
	}
	l.seq++
	l.reopened[item] = l.seq
}

// park stores the item of a computed key as waiting for an input: no time, no failure. When an input settled or the
// item was reopened after since, the judgement is out of date and the item stays due: nothing else would wake it.
func (l *workLedger) park(ctx context.Context, job contracts.Job, day contracts.Day, key contracts.ExpectedKey,
	since uint64,
) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	k := workitem.Key{DatasetID: key.DatasetID, SubjectKey: key.SubjectKey, Day: day}
	it, found, err := l.items.Get(ctx, k)
	if err != nil {
		return fmt.Errorf("read the work item: %w", err)
	}
	next := waitingAt
	if l.reopened[k] > since || l.movedSince(declaredInputs(job, key), day, since) {
		next = l.host.clk.Now().UTC()
		l.wakeAt(next)
	}
	it.Key, it.State, it.Attempts, it.NextTryAt, it.Deadline = k, workitem.StatePending, 0, next, time.Time{}
	return l.put(ctx, it, found)
}

// movedSince reports whether one of the inputs of day settled after since; an input without a day of its own (the
// company facts) counts for every day. The caller holds mu.
func (l *workLedger) movedSince(inputs []contracts.ExpectedKey, day contracts.Day, since uint64) bool {
	return slices.ContainsFunc(inputs, func(in contracts.ExpectedKey) bool {
		key := workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey}
		if l.moved[key] > since {
			return true
		}
		key.Day = day
		return l.moved[key] > since
	})
}

// declaredInputs are the inputs the job declares for key, none for a job that declares none.
func declaredInputs(job contracts.Job, key contracts.ExpectedKey) []contracts.ExpectedKey {
	if d, ok := job.(interface {
		Inputs(contracts.ExpectedKey) []contracts.ExpectedKey
	}); ok {
		return d.Inputs(key)
	}
	return nil
}

// confirmedNone says the input of day has no value: the ledger holds it as confirmed to have none, or it is the facts
// of a company and they will not come (factsNotToCome). The job asks only for an input it lacks. Facts that settled
// after since, the start of its run, may be ones it has not read: they are not taken as absent, and park keeps it due.
func (l *workLedger) confirmedNone(ctx context.Context, day contracts.Day, in contracts.ExpectedKey, since uint64,
) (bool, error) {
	it, found, err := l.items.Get(ctx, workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey, Day: day})
	if err != nil {
		return false, fmt.Errorf("read the work item: %w", err)
	}
	if found && it.State == workitem.StateConfirmedNone {
		return true, nil
	}
	if in.DatasetID != factsDataset {
		return false, nil
	}
	absent, err := l.factsNotToCome(ctx, day, in)
	if err != nil || !absent {
		return false, err
	}
	// Asked after the items are read: a pull notes its inputs as moved before it stores their items.
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.movedSince([]contracts.ExpectedKey{in}, day, since), nil
}

// release makes the computed items due that wait for one of the settled inputs and have all their gates. It runs
// before the inputs are stored, so that a stop in between loses no waiter. The caller holds mu.
func (l *workLedger) release(ctx context.Context, settled map[workitem.Key]bool) error {
	if len(settled) == 0 {
		return nil
	}
	for k := range settled {
		l.noteMoved(k)
	}
	if err := l.reopenDerived(ctx, settled, true); err != nil {
		return err
	}
	jobs := l.computeJobs()
	if len(jobs) == 0 {
		return nil
	}
	open, err := l.items.Due(ctx, farFuture, openLimit)
	if err != nil {
		return fmt.Errorf("read the waiting work items: %w", err)
	}
	now := l.host.clk.Now().UTC()
	var freed []workitem.Item
	for _, it := range open {
		if !computedItem(it) || !it.NextTryAt.Equal(waitingAt) {
			continue
		}
		waits, err := l.waitsFor(ctx, jobs, it, settled)
		if err != nil {
			return err
		}
		if waits {
			it.NextTryAt = now
			freed = append(freed, it)
		}
	}
	if len(freed) == 0 {
		return nil
	}
	if err := l.items.Update(ctx, freed); err != nil {
		return fmt.Errorf("store the work items: %w", err)
	}
	l.wakeAt(now)
	return nil
}

// waitsFor reports whether the waiting item reads one of the settled inputs and has all its gates.
func (l *workLedger) waitsFor(ctx context.Context, jobs []contracts.Job, it workitem.Item, settled map[workitem.Key]bool,
) (bool, error) {
	key := contracts.ExpectedKey{DatasetID: it.DatasetID, SubjectKey: it.SubjectKey}
	for _, job := range jobs {
		keys, err := l.planOf(ctx, job, it.Day)
		if err != nil {
			return false, err
		}
		if !slices.Contains(keys, key) {
			continue
		}
		if !slices.ContainsFunc(declaredInputs(job, key), func(in contracts.ExpectedKey) bool {
			return settled[workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey, Day: it.Day}]
		}) {
			return false, nil
		}
		return l.gatesReady(ctx, job, it.Day, key, settled)
	}
	return false, nil
}

// refused counts a request of the pass that the job refused as a failed try of every due item it was for, with the
// reason: such an item is tried after the waits of a failure and then given up, never asked for ever.
func (l *workLedger) refused(ctx context.Context, job string, day contracts.Day, subjects []string, reason string) error {
	if days, ok := l.daySetOf(job); ok {
		return l.refusedDay(ctx, days, day, subjects, reason)
	}
	set, ok := l.setOf(job)
	if !ok {
		return nil // the computed items count the request itself
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	var changed []workitem.Item
	for _, dataset := range []string{set.dataset, set.refresh, barsHistory} {
		if dataset == "" || (dataset == barsHistory && !set.history) {
			continue
		}
		open, err := l.openItems(ctx, dataset, subjects)
		if err != nil {
			return err
		}
		for _, it := range open {
			if it.Day <= day && !it.NextTryAt.After(now) {
				v := workitem.Decide(it, workitem.Facts{Now: now, Outcome: workitem.OutcomeFailed,
					Reply: "request refused: " + reason})
				changed = append(changed, v.Item)
			}
		}
	}
	return l.update(ctx, changed)
}

// sweptDataset marks, one done item for each job, subject and day, that the ledger was brought up to the stores for
// that day. Until something is due for the subject the stores are not read again for it, also after a restart.
const sweptDataset = "ledger.swept"

func sweptKey(set workSet, subject string, to contracts.Day) workitem.Key {
	return workitem.Key{DatasetID: sweptDataset, SubjectKey: set.job + "|" + subject, Day: to}
}

func (l *workLedger) noteSwept(ctx context.Context, set workSet, subjects []string, to contracts.Day) error {
	marks := make([]workitem.Item, 0, len(subjects))
	for _, s := range subjects {
		marks = append(marks, workitem.Item{Key: sweptKey(set, s, to), State: workitem.StateDone})
	}
	if _, err := l.items.Insert(ctx, marks); err != nil {
		return fmt.Errorf("mark %s as brought up: %w", set.job, err)
	}
	return nil
}

// openBySubject are the open items of the set by subject.
func (l *workLedger) openBySubject(ctx context.Context, set workSet, subjects []string) (map[string][]workitem.Item, error) {
	out := map[string][]workitem.Item{}
	datasets := []string{set.dataset}
	if set.history {
		datasets = append(datasets, barsHistory)
	}
	for _, dataset := range datasets {
		open, err := l.openItems(ctx, dataset, subjects)
		if err != nil {
			return nil, err
		}
		for _, it := range open {
			out[it.SubjectKey] = append(out[it.SubjectKey], it)
		}
	}
	return out, nil
}

// quiet reports whether the stores have nothing to tell about the subject: it was brought up to the day and none of
// its open items is due.
func (l *workLedger) quiet(ctx context.Context, set workSet, subject string, to contracts.Day, open []workitem.Item,
) (bool, error) {
	now := l.host.clk.Now().UTC()
	if slices.ContainsFunc(open, func(it workitem.Item) bool { return !it.NextTryAt.After(now) }) {
		return false, nil
	}
	_, found, err := l.items.Get(ctx, sweptKey(set, subject, to))
	if err != nil {
		return false, fmt.Errorf("read the mark of %s: %w", set.job, err)
	}
	return found, nil
}

// sharedViews are the stored days one check has read, by dataset and range: every subject is read once. A run marks
// its subject as written, which alone is read again.
type sharedViews struct {
	rows map[viewSpan]*viewRows
}

type viewSpan struct {
	dataset  string
	from, to completeness.ObservationDay
}

type viewRows struct {
	days    map[string][]contracts.Day
	written map[string]bool
}
