package main

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the work ledger of fred_series and iv_history. This file brings the
// ledger up to what the stores hold; work_gate.go judges every run of the two jobs and work_pass.go asks for what is
// open.

const (
	// refreshDataset is the ledger dataset of the planned daily refresh of fred_series: one item per series and run day.
	refreshDataset = "fred_series.refresh"
	// openLimit is the most open items one read of the ledger returns.
	openLimit = 100_000
)

// farFuture is after every next time and deadline, so that Due answers every open item.
var farFuture = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// workLedger is the ledger of the two jobs over its stores.
type workLedger struct {
	host  *consoleHost
	items workitem.Store
	// read reads the calendar, the stored days and, for the takeover, the rows of the old fill progress. It runs no pass.
	read *fillPass
	sets []fillSet

	// mu serializes reading and writing the items: runs of several jobs and the pass work on them.
	mu sync.Mutex

	state  sync.Mutex
	nextAt time.Time // when the next pass is due, zero at the start of the process; guarded by state
}

// owns reports whether the ledger does all the automatic asking of the job. A nil ledger owns none.
func (l *workLedger) owns(job string) bool {
	return l != nil && (job == jobFredSeries || baseIDOf(job) == jobIvHistory)
}

func (l *workLedger) setOf(job string) (fillSet, bool) {
	i := slices.IndexFunc(l.sets, func(s fillSet) bool { return s.job == job })
	if i < 0 {
		return fillSet{}, false
	}
	return l.sets[i], true
}

// subjectView is what the ledger holds about one subject after a sync.
type subjectView struct {
	days   []contracts.Day // the expected days and those of the open items, ascending
	valued []contracts.Day // the days with a valid value, ascending
	open   map[contracts.Day]workitem.Verdict
}

func (v *subjectView) hasValue(d contracts.Day) bool {
	_, found := slices.BinarySearch(v.valued, d)
	return found
}

func (v *subjectView) hasLater(d contracts.Day) bool {
	return len(v.valued) > 0 && v.valued[len(v.valued)-1] > d
}

func (v *subjectView) facts(d contracts.Day, now time.Time) workitem.Facts {
	return workitem.Facts{Now: now, HasValue: v.hasValue(d), HasLaterValue: v.hasLater(d)}
}

// covered are the open days a run for day fetches: those after the newest day with a value up to day. rest is the
// first of the days without a session just before day, or day itself: an open day among them is asked for with day
// (requestDay), whose own value then does not end its run.
func (v *subjectView) covered(rest, day contracts.Day) []contracts.Day {
	last := day
	for d := range v.open {
		if d >= rest && d < day {
			last = addDays(rest, -1)
		}
	}
	var from contracts.Day
	for _, d := range v.valued {
		if d <= last {
			from = d
		}
	}
	var out []contracts.Day
	for d := range v.open {
		if d > from && d <= day {
			out = append(out, d)
		}
	}
	slices.Sort(out)
	return out
}

// sync brings the items of the subjects up to the stores for the days up to to, and returns them. An expected day
// without a value and without an answer gets an item, pending or, when the old fill progress had skipped it,
// confirmed_none; a day with a value gets none, and an open item of such a day is done. The caller holds mu.
func (l *workLedger) sync(ctx context.Context, set fillSet, subjects []string, to contracts.Day) (map[string]*subjectView, error) {
	now := l.host.clk.Now().UTC()
	open, err := l.openItems(ctx, set.dataset, subjects)
	if err != nil {
		return nil, err
	}
	rows, err := l.read.rows(ctx, set, subjects)
	if err != nil {
		return nil, err
	}
	onlyValues := set
	onlyValues.noValue = ""
	// Up to today, also beyond to: a later day with a value says that an older one is not just unpublished.
	valued, err := l.read.valued(ctx, onlyValues, fillEpoch, max(to, utcDay(now)))
	if err != nil {
		return nil, err
	}
	answered, err := l.read.valued(ctx, set, fillEpoch, to)
	if err != nil {
		return nil, err
	}
	expected, err := l.expected(ctx, set, subjects, rows, answered, open, to)
	if err != nil {
		return nil, err
	}
	if err := l.host.addConfirmed(ctx, set, expected, answered); err != nil {
		return nil, err
	}
	var lacking []workitem.Item
	for _, subject := range subjects {
		for _, d := range expected[subject] {
			if _, found := slices.BinarySearch(answered[subject], d); found {
				continue
			}
			it := workitem.Item{DatasetID: set.dataset, SubjectKey: subject, Day: d,
				State: workitem.StatePending, NextTryAt: now}
			if slices.Contains(rows[subject].Skipped, d) {
				it.State, it.NextTryAt = workitem.StateConfirmedNone, time.Time{}
			}
			lacking = append(lacking, it)
		}
	}
	if len(lacking) > 0 {
		added, err := l.items.Insert(ctx, lacking)
		if err != nil {
			return nil, fmt.Errorf("add work items of %s: %w", set.dataset, err)
		}
		if added > 0 {
			if open, err = l.openItems(ctx, set.dataset, subjects); err != nil {
				return nil, err
			}
		}
	}
	return l.judgeOpen(ctx, subjects, expected, valued, open, now)
}

// judgeOpen judges every open item against the stored values, stores those that changed and builds the views.
func (l *workLedger) judgeOpen(ctx context.Context, subjects []string, expected, valued map[string][]contracts.Day,
	open []workitem.Item, now time.Time,
) (map[string]*subjectView, error) {
	out := map[string]*subjectView{}
	for _, s := range subjects {
		out[s] = &subjectView{days: slices.Clone(expected[s]), valued: valued[s], open: map[contracts.Day]workitem.Verdict{}}
	}
	var changed []workitem.Item
	for _, it := range open {
		view := out[it.SubjectKey]
		verdict := workitem.Decide(it, view.facts(it.Day, now))
		if verdict.Item != it {
			changed = append(changed, verdict.Item)
		}
		if !verdict.Done {
			view.open[it.Day] = verdict
			view.days = append(view.days, it.Day)
		}
	}
	for _, view := range out {
		slices.Sort(view.days)
		view.days = slices.Compact(view.days)
	}
	return out, l.update(ctx, changed)
}

func (l *workLedger) update(ctx context.Context, items []workitem.Item) error {
	if len(items) == 0 {
		return nil
	}
	if err := l.items.Update(ctx, items); err != nil {
		return fmt.Errorf("store the work items: %w", err)
	}
	return nil
}

// openItems are the open items of the subjects of the dataset.
func (l *workLedger) openItems(ctx context.Context, dataset string, subjects []string) ([]workitem.Item, error) {
	all, err := l.items.Due(ctx, farFuture, openLimit)
	if err != nil {
		return nil, fmt.Errorf("read the open work items: %w", err)
	}
	return slices.DeleteFunc(all, func(it workitem.Item) bool {
		return it.DatasetID != dataset || !slices.Contains(subjects, it.SubjectKey)
	}), nil
}

// expected are the expected days of each subject up to to, from the first day it is known by: its progress, its
// first answered day or its oldest open item. A subject known by none is expected to have the newest day only: the job
// pulls its whole first window for it.
func (l *workLedger) expected(ctx context.Context, set fillSet, subjects []string, rows map[string]fillprogress.Progress,
	answered map[string][]contracts.Day, open []workitem.Item, to contracts.Day,
) (map[string][]contracts.Day, error) {
	today := utcDay(l.host.clk.Now())
	start := map[string]contracts.Day{}
	first := to
	for _, s := range subjects {
		from := rows[s].StartDay
		if from == "" {
			from = rows[s].GapFrom
			if days := answered[s]; len(days) > 0 && (from == "" || days[0] < from) {
				from = days[0]
			}
		}
		for _, it := range open {
			if it.SubjectKey == s && (from == "" || it.Day < from) {
				from = it.Day
			}
		}
		start[s] = from
		if from != "" {
			first = min(first, from)
		}
	}
	days, err := l.read.expectedDays(ctx, set, subjects, first, to, today)
	if err != nil {
		return nil, err
	}
	for s, all := range days {
		if start[s] == "" {
			days[s] = all[max(len(all)-1, 0):]
			continue
		}
		i, _ := slices.BinarySearch(all, start[s])
		days[s] = all[i:]
	}
	return days, nil
}

// restBefore is the first of the days without a session that lead up to day, or day itself when the day before it
// has a session.
func (l *workLedger) restBefore(ctx context.Context, calendar string, day contracts.Day) (contracts.Day, error) {
	rest := day
	for range fillLookback {
		before := addDays(rest, -1)
		s, err := l.read.session(ctx, calendar, before)
		if err != nil || s.IsSession {
			return rest, err
		}
		rest = before
	}
	return rest, nil
}

// closedDay is the newest session whose close is past, empty when there is none in the lookback.
func (l *workLedger) closedDay(ctx context.Context, calendar string, now time.Time) (contracts.Day, error) {
	return l.read.dueDay(ctx, calendar, now.Add(fillLag))
}
