package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the account jobs of the work ledger (account_capture, position_marks,
// statement_capture, option_ledger). Their items are one for each session and subject, due at the slot of the job.

const (
	jobPositionMarks = "position_marks"

	// startedDataset holds, one done item for each job, the first session the ledger keeps items of.
	startedDataset = "ledger.started"
	// jpItems ends the ledger dataset of the items of the Tokyo instance, whose key has the name of the US one.
	jpItems = ".jp"
)

// snapshotWaits are the waits of a snapshot of the present: three tries an hour apart.
var snapshotWaits = []time.Duration{time.Hour, time.Hour}

// daySet is one account job of the ledger.
type daySet struct {
	job, dataset, calendar string
	zone                   *time.Location
	// offset is the time after the anchor at which the items of a session are due; anchor is "session_open", "time" (of
	// day in zone) or else the close.
	offset   time.Duration
	anchor   string
	subjects []string
	// plan gives the subjects of a day for a job whose subjects are its keys; nil: subjects.
	plan func(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error)
	// keySubject is the subject of the one key the job plans for all subjects; empty: a key for each subject.
	keySubject string
	// waits are the waits after a failure; nil: those of the ledger.
	waits []time.Duration
	// source names what the job asks, empty for a job that is not paused when its source is down.
	source string
	// batch runs the items of every subject of a day in one run of the job.
	batch bool
	// capped keeps the first plan of a day as its subjects (publishedJob.capped).
	capped bool
	// todayOnly has no item of a past day: the open ones are only cut off.
	todayOnly bool
	// noneSettles says an explicit "no data" is an answer, not "not ready yet": two of them a day apart end the item.
	noneSettles bool
	// endsWithDay gives an item up when its day ends in zone: the source has only the present.
	endsWithDay bool
	// ranIsDone ends the items of a run without an error also when nothing stored shows it.
	ranIsDone bool
	// after is the job whose run of a day this one reads: the items of the day wait until it has ended.
	after string
	// runs, when set, is run by the gate in place of the job.
	runs contracts.Job
	// option holds the rules of an option job (work_options.go), nil for the other jobs.
	option *optionRules
	// obtained reports whether the stores hold what the item of the day and subject is for.
	obtained func(ctx context.Context, day contracts.Day, subject string) (bool, error)
}

// cutoff is the time the item of day and subject is given up, zero for never.
func (s *daySet) cutoff(day contracts.Day, subject string) time.Time {
	if s.option != nil && s.option.until != nil {
		return s.option.until(day, subject)
	}
	t, ok := completeness.ObservationDay(day).Time()
	if !s.endsWithDay || !ok {
		return time.Time{}
	}
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, s.zone)
}

// itemSubjects are the subjects of the items a run of the key is for.
func (s *daySet) itemSubjects(key string) []string {
	switch {
	case s.plan != nil:
		return []string{key}
	case s.keySubject != "" && key == s.keySubject:
		return s.subjects
	case slices.Contains(s.subjects, key):
		return []string{key}
	}
	return nil
}

// requestSubject is the key subject a request for the item of subject names.
func (s *daySet) requestSubject(subject string) string {
	if s.keySubject != "" {
		return s.keySubject
	}
	return subject
}

// dayItem is a judged item of a day set.
type dayItem struct {
	workitem.Verdict
}

func (i dayItem) open() bool { return !i.Done && i.Item.State != workitem.StateGivenUp }

// The parts of the four jobs the ledger reads what is stored with.
type (
	aliasedJob interface{ Aliases() []string }
	markedJob  interface {
		Marked(ctx context.Context, day contracts.Day) (bool, error)
	}
	// forgetfulJob keeps the result of a day's run until told to forget it.
	forgetfulJob interface{ Forget(day contracts.Day) }
	// failureTeller tells which subjects the run of a day got nothing for, also when it has no error.
	failureTeller interface {
		Failures(day contracts.Day) ([]string, contracts.TypedError)
	}
	fetchedJob interface {
		Fetched(ctx context.Context) (contracts.Day, bool, error)
	}
)

// daySetFor is the set of an account job, false for any other job.
func (l *workLedger) daySetFor(ctx context.Context, job contracts.Job) (*daySet, bool, error) {
	rules := runner.RulesOf(job)
	set := &daySet{job: job.ID(), calendar: rules.Calendar, offset: rules.Offset}
	switch base := baseIDOf(job.ID()); base {
	case jobAccountCapture, jobStatementCapture:
		a, ok := job.(aliasedJob)
		if !ok {
			return nil, false, nil
		}
		aliases := a.Aliases()
		set.dataset = accountCaptureDataset
		if base == jobStatementCapture {
			set.subjects, set.keySubject, set.after = aliases, "flex", jobOptionLedger
			set.obtained = func(ctx context.Context, day contracts.Day, alias string) (bool, error) {
				return l.captured(ctx, day, []string{alias})
			}
			break
		}
		set.subjects, set.waits, set.endsWithDay = []string{"daily"}, snapshotWaits, true
		set.obtained = func(ctx context.Context, day contracts.Day, _ string) (bool, error) {
			return l.captured(ctx, day, aliases)
		}
	case jobPositionMarks:
		m, ok := job.(markedJob)
		if !ok {
			return nil, false, nil
		}
		set.dataset = "account.position_mark"
		if set.calendar == instrumentclass.CalendarJP {
			set.dataset += jpItems
		}
		set.subjects, set.waits, set.endsWithDay, set.ranIsDone = []string{"daily"}, snapshotWaits, true, true
		set.obtained = func(ctx context.Context, day contracts.Day, _ string) (bool, error) { return m.Marked(ctx, day) }
	case jobOptionLedger:
		f, ok := job.(fetchedJob)
		if !ok {
			return nil, false, nil
		}
		keys, _, err := job.Plan(ctx, utcDay(l.host.clk.Now()))
		if err != nil {
			return nil, false, fmt.Errorf("plan %s: %w", job.ID(), err)
		}
		for _, k := range keys {
			set.dataset = k.DatasetID
			set.subjects = append(set.subjects, k.SubjectKey)
		}
		set.ranIsDone = true
		set.obtained = func(ctx context.Context, day contracts.Day, _ string) (bool, error) {
			through, ok, err := f.Fetched(ctx)
			return ok && through >= day, err
		}
	default:
		return nil, false, nil
	}
	zone := marketZone
	if set.calendar == instrumentclass.CalendarJP {
		zone = "Asia/Tokyo"
	}
	var err error
	if set.zone, err = time.LoadLocation(zone); err != nil {
		return nil, false, fmt.Errorf("zone of %s: %w", job.ID(), err)
	}
	return set, true, nil
}

// captured reports whether every alias has a stored capture on day, of whichever source.
func (l *workLedger) captured(ctx context.Context, day contracts.Day, aliases []string) (bool, error) {
	at := completeness.ObservationDay(day)
	for _, alias := range aliases {
		days, err := l.read.viewDays(ctx, viewSpan{accountCaptureDataset, at, at}, alias)
		if err != nil || len(days[alias]) == 0 {
			return false, err
		}
	}
	return true, nil
}

// putDaySet adds the set of a job, in the place of an earlier one of that job.
func (l *workLedger) putDaySet(set *daySet) {
	l.state.Lock()
	defer l.state.Unlock()
	l.days = slices.DeleteFunc(slices.Clone(l.days), func(s *daySet) bool { return s.job == set.job })
	l.days = append(l.days, set)
	// A job built anew plans anew.
	maps.DeleteFunc(l.planned, func(k plannedDay, _ dayPlan) bool { return k.job == set.job })
}

func (l *workLedger) daySets() []*daySet {
	l.state.Lock()
	defer l.state.Unlock()
	return l.days
}

func (l *workLedger) daySetOf(job string) (*daySet, bool) {
	sets := l.daySets()
	i := slices.IndexFunc(sets, func(s *daySet) bool { return s.job == job })
	if i < 0 {
		return nil, false
	}
	return sets[i], true
}

// viewDataset is the dataset the items of the set are about.
func (s *daySet) viewDataset() string {
	return strings.TrimSuffix(strings.TrimSuffix(s.dataset, jpItems), pullItems)
}

// keepsDays reports whether the items of an account job are of the dataset. A nil ledger keeps none.
func (l *workLedger) keepsDays(dataset string) bool {
	return l != nil && slices.ContainsFunc(l.daySets(), func(s *daySet) bool {
		return s.viewDataset() == dataset || s.dataset == dataset
	})
}

// startOf is the first session the set keeps items of. It is fixed when the ledger first sees the job: the newest
// session whose slot has come, or the day after it when that day is over and nothing of it is stored.
func (l *workLedger) startOf(ctx context.Context, s *daySet, now time.Time) (contracts.Day, error) {
	key := workitem.Key{DatasetID: startedDataset, SubjectKey: s.job, Day: ledgerEpoch}
	it, found, err := l.items.Get(ctx, key)
	if err != nil {
		return "", fmt.Errorf("read the start of %s: %w", s.job, err)
	}
	if found {
		return contracts.Day(it.SourceReply), nil
	}
	today := contracts.Day(now.In(s.zone).Format(time.DateOnly))
	start := today
	for n := range dayLookback {
		d := addDays(today, -n)
		sess, err := l.read.session(ctx, s.calendar, d)
		if err != nil {
			return "", err
		}
		if !sess.IsSession || now.Before(s.slot(sess, d)) {
			continue
		}
		start = d
		subjects, err := l.subjectsOn(ctx, s, d)
		if err != nil {
			return "", err
		}
		for _, subject := range subjects {
			if cut := s.cutoff(d, subject); !cut.IsZero() && !now.Before(cut) {
				has, err := s.obtained(ctx, d, subject)
				if err != nil {
					return "", err
				}
				if !has {
					start = addDays(d, 1)
				}
			}
		}
		break
	}
	// Before the start is marked, so that a failed adoption is done again.
	if s.plan != nil {
		if err := l.adopt(ctx, s, start); err != nil {
			return "", err
		}
	}
	mark := workitem.Item{Key: key, State: workitem.StateDone, SourceReply: string(start)}
	if _, err := l.items.Insert(ctx, []workitem.Item{mark}); err != nil {
		return "", fmt.Errorf("mark the start of %s: %w", s.job, err)
	}
	return start, nil
}

// bringDays adds the items of the sessions up to today that are not stored and judges those that are not done against
// the stores. The caller holds mu.
func (l *workLedger) bringDays(ctx context.Context, s *daySet) ([]dayItem, error) {
	return l.bringSome(ctx, s, "", nil)
}

// bringSome is bringDays of one day (empty: every day) and of the subjects only (nil: all): a set has hundreds of
// subjects, and the verdict of one key reads the items of that key alone. The caller holds mu.
func (l *workLedger) bringSome(ctx context.Context, s *daySet, only contracts.Day, of []string) ([]dayItem, error) {
	now := l.host.clk.Now().UTC()
	start, err := l.startOf(ctx, s, now)
	if err != nil {
		return nil, err
	}
	today := contracts.Day(now.In(s.zone).Format(time.DateOnly))
	l.recordHistory(ctx, s, start, now)
	var out []dayItem
	first := max(start, addDays(today, -dayLookback))
	if s.todayOnly {
		// A read of some subjects leaves the days that are over to the pass, which reads them all.
		if of == nil {
			if err := l.cutOff(ctx, s, today, now); err != nil {
				return nil, err
			}
		}
		first = max(first, today)
	}
	last := today
	if only != "" {
		first, last = max(first, only), min(last, only)
	}
	for d := first; d <= last; d = addDays(d, 1) {
		sess, err := l.read.session(ctx, s.calendar, d)
		if err != nil {
			return nil, err
		}
		if !sess.IsSession {
			continue
		}
		subjects, err := l.subjectsOn(ctx, s, d)
		if err != nil {
			return nil, err
		}
		for _, subject := range subjects {
			if of != nil && !slices.Contains(of, subject) {
				continue
			}
			key := workitem.Key{DatasetID: s.dataset, SubjectKey: subject, Day: d}
			v, err := l.judgeDay(ctx, s, key, s.dueOf(sess, d, subject).UTC(), now)
			if err != nil {
				return nil, err
			}
			out = append(out, dayItem{v})
		}
	}
	if s.plan != nil && !s.todayOnly && only == "" {
		return out, l.cover(ctx, out, now)
	}
	return out, nil
}

// cover ends the open items older than a done one of the same subject: a run fetches what is published now, so the
// later run has fetched what they stand for, and running one again would put back an old view. items are by day.
func (l *workLedger) cover(ctx context.Context, items []dayItem, now time.Time) error {
	done := map[string]bool{}
	var covered []workitem.Item
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		switch {
		case it.Item.State == workitem.StateDone:
			done[it.Item.SubjectKey] = true
		case done[it.Item.SubjectKey] && it.open():
			it.Verdict = workitem.Decide(it.Item, workitem.Facts{Now: now, HasValue: true})
			covered = append(covered, it.Item)
		}
	}
	return l.update(ctx, covered)
}

// cutOff judges the open items of the days before today of the subjects the job has today: their day is over.
func (l *workLedger) cutOff(ctx context.Context, s *daySet, today contracts.Day, now time.Time) error {
	subjects, err := l.subjectsOn(ctx, s, today)
	if err != nil {
		return err
	}
	open, err := l.openItems(ctx, s.dataset, subjects)
	if err != nil {
		return err
	}
	for _, it := range open {
		if it.Day >= today {
			continue
		}
		if _, err := l.judgeDay(ctx, s, it.Key, now, now); err != nil {
			return err
		}
	}
	return nil
}

// judgeDay judges the item of key, adding it due at due when it is not stored.
func (l *workLedger) judgeDay(ctx context.Context, s *daySet, key workitem.Key, due, now time.Time) (workitem.Verdict, error) {
	fresh := workitem.Item{Key: key, State: workitem.StatePending, NextTryAt: due}
	it, found, err := l.items.Get(ctx, key)
	if err != nil {
		return workitem.Verdict{}, fmt.Errorf("read the work item of %s: %w", s.job, err)
	}
	if !found {
		it = fresh
		if _, err := l.items.Insert(ctx, []workitem.Item{it}); err != nil {
			return workitem.Verdict{}, fmt.Errorf("add the work item of %s: %w", s.job, err)
		}
	}
	if inputSettled(it) {
		return workitem.Verdict{Item: it, Done: true}, nil
	}
	has, err := s.obtained(ctx, key.Day, key.SubjectKey)
	if err != nil {
		return workitem.Verdict{}, fmt.Errorf("read what %s stored: %w", s.job, err)
	}
	judged := it
	// A run of an option job left running by another process is over: its stock is pulled again at once.
	if s.option != nil && it.State == workitem.StateRunning && !l.started(key) {
		judged.Deadline = now.Add(-time.Nanosecond)
	}
	v := workitem.Decide(judged, workitem.Facts{Now: now, HasValue: has, Waits: s.waits,
		Cutoff: s.cutoff(key.Day, key.SubjectKey)})
	if s.option != nil && v.Item.State == workitem.StateGivenUp && it.State != workitem.StateGivenUp {
		v.Item.SourceReply = s.option.saying(ctx, key, v.Item.SourceReply)
	}
	if v.Item != it {
		// Before it is stored, as release does. The first judgement of an item nobody waited for changes no content.
		if inputEnded(v.Item) && !inputEnded(it) {
			ended := map[workitem.Key]bool{key: true}
			if err := l.reopenDerived(ctx, ended, found && inputSettled(v.Item)); err != nil {
				return v, err
			}
		}
		if err := l.items.Update(ctx, []workitem.Item{v.Item}); err != nil {
			return v, fmt.Errorf("store the work item of %s: %w", s.job, err)
		}
	}
	return v, nil
}

// heldBack reports whether the job s reads from is still to end its run of day: its items of the day are running, or
// due and the owner did not force this run. A run held back uses no try. The caller holds mu.
func (l *workLedger) heldBack(ctx context.Context, s *daySet, day contracts.Day, manual bool) (bool, error) {
	first, ok := l.daySetOf(s.after)
	if !ok {
		return false, nil
	}
	items, err := l.bringDays(ctx, first)
	return slices.ContainsFunc(items, func(i dayItem) bool {
		return i.Item.Day == day && (i.Item.State == workitem.StateRunning || (i.Run && !manual))
	}), err
}

// wantsOf are the items of the set and the days of those that wait for another job.
func (l *workLedger) wantsOf(ctx context.Context, s *daySet) ([]dayItem, map[contracts.Day]bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	items, err := l.bringDays(ctx, s)
	if err != nil {
		return nil, nil, err
	}
	held := map[contracts.Day]bool{}
	for _, it := range items {
		if !it.Run || held[it.Item.Day] {
			continue
		}
		if held[it.Item.Day], err = l.heldBack(ctx, s, it.Item.Day, false); err != nil {
			return nil, nil, err
		}
	}
	return items, held, nil
}

// dayWants are the requests of the account jobs whose items may run, and the earliest time after now one of the others
// may run or ends. A job whose stores cannot be read is left for the next pass.
func (l *workLedger) dayWants(ctx context.Context, now time.Time) (wants []workWant, wake time.Time) {
	for _, s := range l.daySets() {
		items, held, err := l.wantsOf(ctx, s)
		if err != nil {
			l.host.workWarn("account items not asked", err)
			wake = earliest(wake, now.Add(catchUpEvery))
			continue
		}
		byDay := map[contracts.Day][]string{}
		paused := l.pausedUntil(s.source)
		if !paused.IsZero() {
			wake = earliest(wake, paused)
		}
		for _, it := range items {
			if it.Run && !paused.IsZero() {
				continue
			}
			if it.Run && !held[it.Item.Day] {
				byDay[it.Item.Day] = append(byDay[it.Item.Day], s.requestSubject(it.Item.SubjectKey))
				continue
			}
			if !it.open() {
				continue
			}
			for _, at := range []time.Time{it.Item.NextTryAt, s.cutoff(it.Item.Day, it.Item.SubjectKey)} {
				if at.After(now) {
					wake = earliest(wake, at)
				}
			}
		}
		for day, subjects := range byDay {
			slices.Sort(subjects)
			wants = append(wants, workWant{dataset: s.dataset, job: s.job, day: day, subjects: slices.Compact(subjects)})
		}
	}
	return wants, wake
}

// failures are the subjects a run got nothing for.
type failures struct {
	subjects []string
	cause    contracts.TypedError
}

// dayGate is an account job behind the ledger: a run no item of its day allows does not reach the source.
type dayGate struct {
	contracts.Job
	ledger *workLedger
	set    *daySet
}

var _ runner.Ledgered = dayGate{}

// Rules are the rules of the job.
func (g dayGate) Rules() runner.JobRules { return runner.RulesOf(g.Job) }

// LedgerCheck shares nothing: the items of a day set are few.
func (g dayGate) LedgerCheck(ctx context.Context) context.Context { return ctx }

// itemsFor brings the set up and returns the items of the day a run of the key is for. The caller holds mu.
func (g dayGate) itemsFor(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) ([]dayItem, error) {
	subjects := g.set.itemSubjects(key.SubjectKey)
	if len(subjects) == 0 {
		return nil, nil
	}
	return g.ledger.bringSome(ctx, g.set, day, subjects)
}

// LedgerVerdict says whether a run of the key may start, without starting one.
func (g dayGate) LedgerVerdict(ctx context.Context, day contracts.Day, key contracts.ExpectedKey,
) (runner.LedgerVerdict, error) {
	g.ledger.mu.Lock()
	defer g.ledger.mu.Unlock()
	items, err := g.itemsFor(ctx, day, key)
	if err != nil {
		return runner.LedgerVerdict{}, err
	}
	held, err := g.ledger.heldBack(ctx, g.set, day, false)
	if err != nil {
		return runner.LedgerVerdict{}, err
	}
	now := g.ledger.host.clk.Now().UTC()
	var next time.Time
	for _, it := range items {
		if it.Run && held {
			return runner.LedgerVerdict{State: runner.LedgerWaiting}, nil
		}
		if paused := g.ledger.pausedUntil(g.set.source); it.Run && !paused.IsZero() {
			return laterAt(paused), nil
		}
		if it.Run {
			return runner.LedgerVerdict{State: runner.LedgerRun}, nil
		}
		at := it.Item.NextTryAt
		if it.Item.State == workitem.StateRunning {
			at = it.Item.Deadline
		}
		if it.open() && at.After(now) {
			next = earliest(next, at)
		}
	}
	if !next.IsZero() {
		return laterAt(next), nil
	}
	return runner.LedgerVerdict{State: runner.LedgerSettled}, nil
}

// Run runs the keys the ledger allows, as gatedJob.Run does.
func (g dayGate) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	return runEach(keys, func(k contracts.ExpectedKey) contracts.JobResult { return g.runKey(ctx, day, k) })
}

func (g dayGate) runKey(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) contracts.JobResult {
	l := g.ledger
	if g.byHandWithoutItems(ctx, day, key) {
		return g.Job.Run(ctx, day, []contracts.ExpectedKey{key})
	}
	items, blocked, err := g.admit(ctx, day, key)
	if err != nil {
		l.host.workWarn("work ledger not read, run not started", err)
		return contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: not read"}}
	}
	if blocked != nil {
		if l.host.log != nil {
			l.host.log.Warn("run not allowed by the work ledger, blocked", "component", "ot", "job", g.ID(),
				"day", string(day), "dataset", key.DatasetID, "subject", key.SubjectKey)
		}
		return *blocked
	}
	keys := []contracts.ExpectedKey{key}
	if g.set.batch {
		keys = keysOf(key.DatasetID, items)
	}
	if f, ok := g.Job.(forgetfulJob); ok {
		f.Forget(day) // a try of the ledger asks the source again, whatever an earlier run of the day got
	}
	res := g.Job.Run(ctx, day, keys)
	var failed failures
	if t, ok := g.Job.(failureTeller); ok {
		failed.subjects, failed.cause = t.Failures(day)
	}
	if failed.cause != nil {
		l.pauseSource(g.set.source, failed.cause)
	} else {
		l.pauseSource(g.set.source, res.Err)
	}
	// The data is stored: the items are written also when the run was cut.
	if err := g.settle(context.WithoutCancel(ctx), items, res, failed, ctx.Err() != nil); err != nil {
		l.host.workWarn("work ledger not written", err)
	}
	return res
}

// admit marks the items a run of the key may run as running and returns them; a run the owner forced runs every one
// that is not done. blocked answers the runner when there is none.
func (g dayGate) admit(ctx context.Context, day contracts.Day, key contracts.ExpectedKey,
) (run []workitem.Item, blocked *contracts.JobResult, err error) {
	l := g.ledger
	l.mu.Lock()
	defer l.mu.Unlock()
	items, err := g.itemsFor(ctx, day, key)
	if err != nil {
		return nil, nil, err
	}
	manual := ctx.Value(manualRunKey{}) != nil
	done, waits := len(items) > 0, false
	for _, it := range items {
		if it.Run || (manual && !it.Done) {
			run = append(run, it.Item)
		}
		done, waits = done && it.Done, waits || it.open()
	}
	held, err := l.heldBack(ctx, g.set, day, manual)
	if err != nil {
		return nil, nil, err
	}
	// A source that is down is not asked; its items wait with their counts.
	held = held || !manual && !l.pausedUntil(g.set.source).IsZero()
	if g.set.batch && len(run) > 0 {
		if run, err = g.withOthers(ctx, day, run); err != nil {
			return nil, nil, err
		}
	}
	switch {
	case len(run) > 0 && !held:
		l.noteStarted(run)
		return run, nil, l.markRunning(ctx, run, runner.RulesOf(g.Job).RunBound)
	case done:
		return nil, &contracts.JobResult{Returned: 1, Usable: 1}, nil
	case waits:
		return nil, &contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: " + g.ID() + " waits",
			waits: true}}, nil
	}
	return nil, &contracts.JobResult{Err: ledgerError{kind: contracts.NoValue, text: "work ledger: no value to ask for"}}, nil
}

// withOthers adds the items of the other subjects of day that may run: the one run serves them too.
func (g dayGate) withOthers(ctx context.Context, day contracts.Day, run []workitem.Item) ([]workitem.Item, error) {
	all, err := g.ledger.bringSome(ctx, g.set, day, nil)
	if err != nil {
		return nil, err
	}
	for _, it := range all {
		if it.Run &&
			!slices.ContainsFunc(run, func(r workitem.Item) bool { return r.Key == it.Item.Key }) {
			run = append(run, it.Item)
		}
	}
	return run, nil
}

// keysOf are the keys of the subjects of the items, in the dataset of the job's keys.
func keysOf(dataset string, items []workitem.Item) []contracts.ExpectedKey {
	out := make([]contracts.ExpectedKey, 0, len(items))
	for _, it := range items {
		out = append(out, contracts.ExpectedKey{DatasetID: dataset, SubjectKey: it.SubjectKey})
	}
	return out
}

// byHandWithoutItems says the owner forced a run of a planned job for a day the ledger keeps no item of, which runs as
// asked. A failed read leaves it to admit.
func (g dayGate) byHandWithoutItems(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) bool {
	if g.set.plan == nil || ctx.Value(manualRunKey{}) == nil {
		return false
	}
	g.ledger.mu.Lock()
	defer g.ledger.mu.Unlock()
	items, err := g.itemsFor(ctx, day, key)
	return err == nil && len(items) == 0
}

// settle judges the items of a run by what is stored and how it ended, then brings up the other account jobs, whose
// items the run may have filled (a statement fills a snapshot).
func (g dayGate) settle(ctx context.Context, items []workitem.Item, res contracts.JobResult, failed failures, cut bool,
) error {
	l := g.ledger
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	var errs []error
	for i, it := range items {
		has, err := g.set.obtained(ctx, it.Day, it.SubjectKey)
		errs = append(errs, err)
		res := res
		if slices.Contains(failed.subjects, it.SubjectKey) {
			res = contracts.JobResult{Err: failed.cause}
		}
		facts := g.set.runFacts(ctx, it, res, cut, now, has)
		items[i] = workitem.Decide(it, facts).Item
		if items[i].NextTryAt.After(now) {
			l.wakeAt(items[i].NextTryAt)
		}
	}
	errs = append(errs, l.update(ctx, items))
	// The run of a later day covers the older items of its subjects.
	if g.set.plan != nil && !g.set.todayOnly {
		subjects := make([]string, 0, len(items))
		for _, it := range items {
			subjects = append(subjects, it.SubjectKey)
		}
		_, err := l.bringSome(ctx, g.set, "", subjects)
		errs = append(errs, err)
	}
	// What waited for this run is asked for at the next turn.
	if slices.ContainsFunc(l.daySets(), func(s *daySet) bool { return s.after == g.set.job }) {
		l.wakeAt(now)
	}
	for _, other := range l.daySets() {
		// Only the account jobs fill each other's items.
		if other.job != g.set.job && g.set.plan == nil && other.plan == nil {
			_, err := l.bringDays(ctx, other)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// refusedDay is refused for an account job: its due items of the day count a failed try.
func (l *workLedger) refusedDay(ctx context.Context, s *daySet, day contracts.Day, subjects []string, reason string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	items, err := l.bringDays(ctx, s)
	if err != nil {
		return err
	}
	now := l.host.clk.Now().UTC()
	var changed []workitem.Item
	for _, it := range items {
		if it.Run && it.Item.Day == day && slices.Contains(subjects, s.requestSubject(it.Item.SubjectKey)) {
			changed = append(changed, workitem.Decide(it.Item, workitem.Facts{Now: now, Outcome: workitem.OutcomeFailed,
				Reply: "request refused: " + reason, Waits: s.waits, Cutoff: s.cutoff(day, it.Item.SubjectKey)}).Item)
		}
	}
	return l.update(ctx, changed)
}

// keySubjects are the key subjects a run of job for the items of subjects names: an account job may plan one key for
// all of them.
func (l *workLedger) keySubjects(job string, subjects []string) []string {
	s, ok := l.daySetOf(job)
	if !ok || s.keySubject == "" || len(subjects) == 0 {
		return subjects
	}
	return []string{s.keySubject}
}
