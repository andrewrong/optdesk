package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the work ledger of fred_series, iv_history, bars_refresh and fx_refresh. This file brings the
// ledger up to what the stores hold; work_gate.go judges every run of the two jobs and work_pass.go asks for what is
// open.

// openLimit is the most open items one read of the ledger returns.
const openLimit = 100_000

// farFuture is after every next time and deadline, so that Due answers every open item.
var farFuture = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// workLedger is the ledger of the jobs over its stores.
type workLedger struct {
	host  *consoleHost
	items workitem.Store
	// read reads the calendar and the stored days. It runs no pass.
	read *ledgerReader
	sets []workSet
	// days are the account jobs (work_days.go); guarded by state.
	days []*daySet
	// derived are the derived jobs (work_derived.go); guarded by state.
	derived []*derivedSet
	// dueOnly says the ticker runs by the ledger: no pass but the due query and the daily audit (work_due.go).
	// Guarded by state.
	dueOnly bool

	// mu serializes reading and writing the items: runs of several jobs and the pass work on them.
	mu sync.Mutex

	state sync.Mutex
	// passed is set once the process has made a pass; guarded by mu.
	passed bool
	// seq counts the changes that may end a wait; moved holds the count at which an input last settled, reopened
	// that at which a computed item was last set back to pending. All three are guarded by mu.

	seq             uint64
	moved, reopened map[workitem.Key]uint64
	// scheduled are the datasets of the jobs that run by their schedule alone, by job; guarded by state.
	scheduled map[string]string
	// running are the items this process has marked running; guarded by state.
	running map[workitem.Key]bool
	// released are the computed items this process made due because their facts will not come; guarded by mu.
	released map[workitem.Key]bool
	// recorded are the day sets whose history this process has recorded; guarded by mu.
	recorded map[string]bool

	nextAt time.Time // when the next pass is due, zero at the start of the process; guarded by state
	// plans are the keys compute_figures planned since the last pass, by job and day; guarded by state.
	plans map[string][]contracts.ExpectedKey
	// paused holds, by source, until when no item of it runs; guarded by state.
	paused map[string]time.Time
	// planned holds what the publication jobs planned by job and day; guarded by state.
	planned map[plannedDay]dayPlan
}

// owns reports whether the ledger does all the automatic asking of the job. A nil ledger owns none.
func (l *workLedger) owns(job string) bool {
	if l == nil {
		return false
	}
	if l.scheduledJobRuns(job) {
		return true
	}
	_, has := l.setOf(job)
	if _, day := l.daySetOf(job); day {
		return true
	}
	if _, derived := l.derivedOf(job); derived {
		return true
	}
	return has || job == jobFredSeries || baseIDOf(job) == jobIvHistory || baseIDOf(job) == jobCompute
}

// keeps reports whether the ledger finds every gap of the dataset, so that no other pass looks for them.
func (l *workLedger) keeps(dataset string) bool {
	return l.keepsDays(dataset) || slices.Contains(l.scheduledDatasets(), dataset) || l != nil && (dataset == barsDataset || dataset == fxDataset) &&
		slices.ContainsFunc(l.sets, func(s workSet) bool { return s.dataset == dataset })
}

func (l *workLedger) setOf(job string) (workSet, bool) {
	i := slices.IndexFunc(l.sets, func(s workSet) bool { return s.job == job })
	if i < 0 {
		return workSet{}, false
	}
	return l.sets[i], true
}

// subjectView is what the ledger holds about one subject after a sync.
type subjectView struct {
	days   []contracts.Day // the expected days and those of the open items, ascending
	valued []contracts.Day // the days with a valid value, ascending
	open   map[contracts.Day]workitem.Verdict
	pulls  []workitem.Verdict // the open whole-history pulls of the subject
}

// pullMayRun reports whether a whole-history pull of the subject may run now with a run for day.
func (v *subjectView) pullMayRun(day contracts.Day) bool {
	return slices.ContainsFunc(v.pulls, func(p workitem.Verdict) bool { return p.Run && p.Item.Day <= day })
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
// without a value and without an answer gets a pending item; a day with a value gets none, and an open item of such a day is done. The caller holds mu.
func (l *workLedger) sync(ctx context.Context, set workSet, subjects []string, to contracts.Day) (map[string]*subjectView, error) {
	now := l.host.clk.Now().UTC()
	open, err := l.openItems(ctx, set.dataset, subjects)
	if err != nil {
		return nil, err
	}
	valued, answered, err := l.stored(ctx, set, to)
	if err != nil {
		return nil, err
	}
	waiting, listed, err := l.newSubjects(ctx, set, subjects, valued)
	if err != nil {
		return nil, err
	}
	expected, err := l.expected(ctx, set, subjects, answered, open, to)
	if err != nil {
		return nil, err
	}
	// A subject whose history is not pulled yet has no item for a day.
	for subject := range waiting {
		delete(expected, subject)
	}
	// Nor has a new stock one for a day before its first bar: it was not listed yet.
	for subject, first := range listed {
		i, _ := slices.BinarySearch(expected[subject], first)
		expected[subject] = expected[subject][i:]
	}
	var lacking []workitem.Item
	for _, subject := range subjects {
		for _, d := range expected[subject] {
			if _, found := slices.BinarySearch(answered[subject], d); found {
				continue
			}
			lacking = append(lacking, workitem.Item{DatasetID: set.dataset, SubjectKey: subject, Day: d,
				State: workitem.StatePending, NextTryAt: now})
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
	views, err := l.judgeOpen(ctx, subjects, expected, valued, open, now)
	if err == nil {
		err = l.noteSwept(ctx, set, subjects, to)
	}
	if err != nil || !set.history {
		return views, err
	}
	pulls, err := l.openItems(ctx, barsHistory, subjects)
	if err != nil {
		return nil, err
	}
	for _, it := range pulls {
		views[it.SubjectKey].pulls = append(views[it.SubjectKey].pulls, workitem.Decide(it, workitem.Facts{Now: now}))
	}
	return views, nil
}

// stored are the days with a value, and those up to to the source has answered. Up to today, also beyond to: a later
// day with a value says that an older one is not just unpublished.
func (l *workLedger) stored(ctx context.Context, set workSet, to contracts.Day) (valued, answered map[string][]contracts.Day, err error) {
	from := cmp.Or(set.start, ledgerEpoch)
	onlyValues := set
	onlyValues.noValue = ""
	valued, err = l.read.valued(ctx, onlyValues, from, max(to, utcDay(l.host.clk.Now())))
	if err != nil {
		return nil, nil, err
	}
	if set.noValue != "" {
		answered, err = l.read.valued(ctx, set, from, to)
		return valued, answered, err
	}
	answered = map[string][]contracts.Day{}
	for subject, days := range valued {
		n, found := slices.BinarySearch(days, to)
		if found {
			n++
		}
		answered[subject] = slices.Clone(days[:n])
	}
	return valued, answered, nil
}

// newSubjects gives a subject of a set with history that has no stored day the item of its history, and closes that
// item once a day is stored. It returns the subjects whose history is not stored (waiting or given up) and, for those
// that got such an item and have stored days, the first of them.
func (l *workLedger) newSubjects(ctx context.Context, set workSet, subjects []string, valued map[string][]contracts.Day,
) (waiting map[string]bool, listed map[string]contracts.Day, err error) {
	waiting, listed = map[string]bool{}, map[string]contracts.Day{}
	if !set.history {
		return waiting, listed, nil
	}
	now := l.host.clk.Now().UTC()
	for _, subject := range subjects {
		key := workitem.Key{DatasetID: barsHistory, SubjectKey: subject, Day: set.start}
		it, found, err := l.items.Get(ctx, key)
		if err != nil {
			return nil, nil, fmt.Errorf("read the history item of %s: %w", subject, err)
		}
		has := len(valued[subject]) > 0
		if found && has {
			listed[subject] = valued[subject][0]
		}
		switch {
		case !found && !has:
			waiting[subject] = true
			if _, err := l.items.Insert(ctx, []workitem.Item{{Key: key, State: workitem.StatePending, NextTryAt: now}}); err != nil {
				return nil, nil, fmt.Errorf("add the history item of %s: %w", subject, err)
			}
		case !found || it.State == workitem.StateDone:
		case has:
			if err := l.update(ctx, []workitem.Item{workitem.Decide(it, workitem.Facts{Now: now, HasValue: true}).Item}); err != nil {
				return nil, nil, err
			}
		default:
			waiting[subject] = true
		}
	}
	return waiting, listed, nil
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
	settled, ended := map[workitem.Key]bool{}, map[workitem.Key]bool{}
	for _, it := range items {
		if !computedItem(it) && inputSettled(it) {
			settled[it.Key] = true
		}
		if inputEnded(it) {
			ended[it.Key] = true
		}
	}
	if err := l.release(ctx, settled); err != nil {
		return err
	}
	// Also the given up and the computed ones: a derived item does not wait for what will not change.
	if err := l.reopenDerived(ctx, ended, false); err != nil {
		return err
	}
	if err := l.items.Update(ctx, items); err != nil {
		return fmt.Errorf("store the work items: %w", err)
	}
	for _, it := range items {
		if !settledWithoutValue(it) {
			continue
		}
		if err := l.host.settleKey(ctx, it.Day, contracts.ExpectedKey{DatasetID: it.DatasetID, SubjectKey: it.SubjectKey}); err != nil {
			return err
		}
	}
	return nil
}

// settledWithoutValue says the ledger will ask no more for the item and has no value of it.
func settledWithoutValue(it workitem.Item) bool {
	return it.State == workitem.StateGivenUp || it.State == workitem.StateConfirmedNone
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

// expected are the expected days of each subject up to to, from the first day it is known by: its first answered
// day or its oldest open item, unless the set has a start. A subject known by none is expected to have the newest day only: the job
// pulls its whole first window for it.
func (l *workLedger) expected(ctx context.Context, set workSet, subjects []string,
	answered map[string][]contracts.Day, open []workitem.Item, to contracts.Day,
) (map[string][]contracts.Day, error) {
	today := utcDay(l.host.clk.Now())
	start := map[string]contracts.Day{}
	first := to
	for _, s := range subjects {
		from := set.start
		if from == "" {
			if days := answered[s]; len(days) > 0 {
				from = days[0]
			}
			for _, it := range open {
				if it.SubjectKey == s && (from == "" || it.Day < from) {
					from = it.Day
				}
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
	for range dayLookback {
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
	return l.read.dueDay(ctx, calendar, now.Add(dueLag))
}
