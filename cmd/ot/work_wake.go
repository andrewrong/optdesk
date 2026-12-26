package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/presence"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: a fetched value that is new or changed sets the computed items that read
// it back to pending, and the pass asks compute_figures for them. A write of the same value changes nothing.

// wakeDays is how many calendar days back a fetched value wakes computed items. A trial value.
const wakeDays = 30

// computeJobs are the compute_figures jobs of the host, one for each market.
func (l *workLedger) computeJobs() []contracts.Job {
	jobs, _, _ := l.host.current()
	return slices.DeleteFunc(slices.Clone(jobs), func(j contracts.Job) bool { return baseIDOf(j.ID()) != jobCompute })
}

// values are the values of the subject a run of the set may change, by day. ok is false when there is nothing to
// compare: no figure is computed, none reads the dataset or the store cannot be read, which is logged.
func (l *workLedger) values(ctx context.Context, set workSet, subject string) (map[contracts.Day]string, bool) {
	view := set.viewName()
	switch set.dataset {
	case barsDataset:
		view = presence.PriceBarCloses
	case fxDataset:
		return nil, false
	}
	if len(l.computeJobs()) == 0 {
		return nil, false
	}
	today := utcDay(l.host.clk.Now())
	rows, err := l.read.obs.View(ctx, view, subject, completeness.ObservationDay(addDays(today, -wakeDays)),
		completeness.ObservationDay(today))
	if err != nil {
		l.host.workWarn("values not compared, computed items not woken", err)
		return nil, false
	}
	out := map[contracts.Day]string{}
	for _, r := range rows {
		out[contracts.Day(r.Key.Day)] = string(r.Status) + "|" + r.Value
	}
	return out, true
}

// wrote compares the values of the subject with those before a run and wakes the items that read a changed one.
func (l *workLedger) wrote(ctx context.Context, set workSet, subject string, before map[contracts.Day]string) {
	after, ok := l.values(ctx, set, subject)
	if !ok {
		return
	}
	var changed []contracts.Day
	for d, v := range after {
		if before[d] != v {
			changed = append(changed, d)
		}
	}
	for d := range before {
		if _, ok := after[d]; !ok {
			changed = append(changed, d)
		}
	}
	if len(changed) == 0 {
		return
	}
	input := contracts.ExpectedKey{DatasetID: set.dataset, SubjectKey: subject}
	if err := l.wake(ctx, input, changed); err != nil {
		l.host.workWarn("computed items not woken", err)
		return
	}
	l.wakeAt(l.host.clk.Now())
}

// wake sets back to pending the items that read input, of the days from the first changed one. An item of a changed
// day that is not stored yet is added, unless the day is today: today's figures are the scheduled run's.
func (l *workLedger) wake(ctx context.Context, input contracts.ExpectedKey, changed []contracts.Day) error {
	now := l.host.clk.Now().UTC()
	today := utcDay(now)
	for _, job := range l.computeJobs() {
		days, err := l.read.sessions(ctx, runner.RulesOf(job).Calendar, slices.Min(changed), today)
		if err != nil {
			return err
		}
		for _, day := range days {
			keys, err := l.planOf(ctx, job, day)
			if err != nil {
				return err
			}
			if err := l.reopen(ctx, dependents(job, keys, input), day, day < today && slices.Contains(changed, day), now); err != nil {
				return err
			}
		}
	}
	return nil
}

// reopen sets the items of the keys of day back to pending, adding the missing ones when add is set.
func (l *workLedger) reopen(ctx context.Context, keys []contracts.ExpectedKey, day contracts.Day, add bool,
	now time.Time,
) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, k := range keys {
		key := workitem.Key{DatasetID: k.DatasetID, SubjectKey: k.SubjectKey, Day: day}
		it, found, err := l.items.Get(ctx, key)
		if err != nil {
			return fmt.Errorf("read the work item: %w", err)
		}
		if !found && !add {
			continue
		}
		it.Key, it.State, it.Attempts, it.NextTryAt, it.Deadline = key, workitem.StatePending, 0, now, time.Time{}
		l.noteReopened(key)
		if err := l.put(ctx, it, found); err != nil {
			return err
		}
	}
	return nil
}

// dependents are the keys that read input, directly or through another of the keys.
func dependents(job contracts.Job, keys []contracts.ExpectedKey, input contracts.ExpectedKey) []contracts.ExpectedKey {
	d, ok := job.(interface {
		Inputs(contracts.ExpectedKey) []contracts.ExpectedKey
	})
	if !ok {
		return nil
	}
	changed := map[contracts.ExpectedKey]bool{input: true}
	var out []contracts.ExpectedKey
	for n := -1; n != len(out); {
		n = len(out)
		for _, k := range keys {
			if !changed[k] && slices.ContainsFunc(d.Inputs(k), func(in contracts.ExpectedKey) bool { return changed[in] }) {
				changed[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// planOf is the keys job plans for day, asked once between two passes.
func (l *workLedger) planOf(ctx context.Context, job contracts.Job, day contracts.Day) ([]contracts.ExpectedKey, error) {
	id := job.ID() + "|" + string(day)
	l.state.Lock()
	keys, ok := l.plans[id]
	l.state.Unlock()
	if ok {
		return keys, nil
	}
	keys, _, err := job.Plan(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("plan %s of %s: %w", job.ID(), day, err)
	}
	l.state.Lock()
	defer l.state.Unlock()
	if l.plans == nil {
		l.plans = map[string][]contracts.ExpectedKey{}
	}
	l.plans[id] = keys
	return keys, nil
}

func (l *workLedger) forgetPlans() {
	l.state.Lock()
	defer l.state.Unlock()
	l.plans = nil
}

// computedItem says the item is one of compute_figures: a reading that is not the implied volatility of iv_history.
func computedItem(it workitem.Item) bool {
	return it.DatasetID == readingsDataset && !strings.HasPrefix(it.SubjectKey, "market.iv_ibkr|")
}

// computeWants are the requests for the computed items that are due, one by job and day, each with its items. An item
// no job plans any more is done.
func (l *workLedger) computeWants(ctx context.Context) ([]workWant, error) {
	jobs := l.computeJobs()
	if len(jobs) == 0 {
		return nil, nil
	}
	if err := l.releaseAbsent(ctx, jobs); err != nil {
		return nil, err
	}
	now := l.host.clk.Now().UTC()
	since := l.mark()
	l.mu.Lock()
	due, err := l.items.Due(ctx, now, openLimit)
	l.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("read the due work items: %w", err)
	}
	byDay := map[contracts.Day]map[string]workitem.Item{}
	for _, it := range due {
		if !computedItem(it) {
			continue
		}
		if byDay[it.Day] == nil {
			byDay[it.Day] = map[string]workitem.Item{}
		}
		byDay[it.Day][it.SubjectKey] = it
	}
	var wants []workWant
	var unplanned []workitem.Item
	for _, day := range slices.Sorted(maps.Keys(byDay)) {
		left := byDay[day]
		for _, job := range jobs {
			keys, err := l.planOf(ctx, job, day)
			if err != nil {
				return nil, err
			}
			w := workWant{dataset: readingsDataset, job: job.ID(), day: day}
			for _, k := range keys {
				if it, ok := left[k.SubjectKey]; ok {
					ready, err := l.gatesReady(ctx, job, day, k, nil)
					if err != nil {
						return nil, err
					}
					if !ready {
						if err := l.park(ctx, job, day, k, since); err != nil {
							return nil, err
						}
						delete(left, k.SubjectKey)
						continue
					}
					w.subjects = append(w.subjects, k.SubjectKey)
					w.items = append(w.items, it)
					delete(left, k.SubjectKey)
				}
			}
			if len(w.subjects) > 0 {
				slices.Sort(w.subjects)
				wants = append(wants, w)
			}
		}
		for _, it := range left {
			unplanned = append(unplanned, workitem.Decide(it, workitem.Facts{Now: now, HasValue: true}).Item)
		}
	}
	slices.SortFunc(unplanned, func(a, b workitem.Item) int { return cmp.Compare(a.SubjectKey, b.SubjectKey) })
	l.mu.Lock()
	defer l.mu.Unlock()
	return wants, l.update(ctx, unplanned)
}

// markAsked counts the request for each item as an attempt: one that is not computed by it is asked again after the
// waits of a failure, and given up after the last. An item written since it was read, by a run or a wake, is left as
// it is. It returns the earliest next time.
func (l *workLedger) markAsked(ctx context.Context, items []workitem.Item) (time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	var next time.Time
	var changed []workitem.Item
	for _, it := range items {
		current, found, err := l.items.Get(ctx, it.Key)
		if err != nil {
			return next, fmt.Errorf("read the work item: %w", err)
		}
		if !found || current != it {
			continue
		}
		v := workitem.Decide(it, workitem.Facts{Now: now, Outcome: workitem.OutcomeFailed, Reply: "asked, not computed"})
		changed = append(changed, v.Item)
		next = earliest(next, v.Item.NextTryAt)
	}
	return next, l.update(ctx, changed)
}
