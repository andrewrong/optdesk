package main

import (
	"context"
	"errors"
	"fmt"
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
	// offset is the time after the close at which the items of a session are due.
	offset   time.Duration
	subjects []string
	// keySubject is the subject of the one key the job plans for all subjects; empty: a key for each subject.
	keySubject string
	// waits are the waits after a failure; nil: those of the ledger.
	waits []time.Duration
	// endsWithDay gives an item up when its day ends in zone: the source has only the present.
	endsWithDay bool
	// ranIsDone ends the items of a run without an error also when nothing stored shows it.
	ranIsDone bool
	// after is the job whose run of a day this one reads: the items of the day wait until it has ended.
	after string
	// obtained reports whether the stores hold what the item of the day and subject is for.
	obtained func(ctx context.Context, day contracts.Day, subject string) (bool, error)
}

// cutoff is the time the item of day is given up, zero for never.
func (s *daySet) cutoff(day contracts.Day) time.Time {
	t, ok := completeness.ObservationDay(day).Time()
	if !s.endsWithDay || !ok {
		return time.Time{}
	}
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, s.zone)
}

// itemSubjects are the subjects of the items a run of the key is for.
func (s *daySet) itemSubjects(key string) []string {
	switch {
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

// keepsDays reports whether the items of an account job are of the dataset. A nil ledger keeps none.
func (l *workLedger) keepsDays(dataset string) bool {
	return l != nil && slices.ContainsFunc(l.daySets(), func(s *daySet) bool {
		return strings.TrimSuffix(s.dataset, jpItems) == dataset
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
		if !sess.IsSession || now.Before(sess.CloseAt.Add(s.offset)) {
			continue
		}
		start = d
		if cut := s.cutoff(d); !cut.IsZero() && !now.Before(cut) {
			for _, subject := range s.subjects {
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
	mark := workitem.Item{Key: key, State: workitem.StateDone, SourceReply: string(start)}
	if _, err := l.items.Insert(ctx, []workitem.Item{mark}); err != nil {
		return "", fmt.Errorf("mark the start of %s: %w", s.job, err)
	}
	return start, nil
}

// bringDays adds the items of the sessions up to today that are not stored and judges those that are not done against
// the stores. The caller holds mu.
func (l *workLedger) bringDays(ctx context.Context, s *daySet) ([]dayItem, error) {
	now := l.host.clk.Now().UTC()
	start, err := l.startOf(ctx, s, now)
	if err != nil {
		return nil, err
	}
	today := contracts.Day(now.In(s.zone).Format(time.DateOnly))
	var out []dayItem
	for d := max(start, addDays(today, -dayLookback)); d <= today; d = addDays(d, 1) {
		sess, err := l.read.session(ctx, s.calendar, d)
		if err != nil {
			return nil, err
		}
		if !sess.IsSession {
			continue
		}
		for _, subject := range s.subjects {
			key := workitem.Key{DatasetID: s.dataset, SubjectKey: subject, Day: d}
			v, err := l.judgeDay(ctx, s, key, sess.CloseAt.Add(s.offset).UTC(), now)
			if err != nil {
				return nil, err
			}
			out = append(out, dayItem{v})
		}
	}
	return out, nil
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
	v := workitem.Decide(it, workitem.Facts{Now: now, HasValue: has, Waits: s.waits, Cutoff: s.cutoff(key.Day)})
	if v.Item != it {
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
		for _, it := range items {
			if it.Run && !held[it.Item.Day] {
				byDay[it.Item.Day] = append(byDay[it.Item.Day], s.requestSubject(it.Item.SubjectKey))
				continue
			}
			if !it.open() {
				continue
			}
			for _, at := range []time.Time{it.Item.NextTryAt, s.cutoff(it.Item.Day)} {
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
	all, err := g.ledger.bringDays(ctx, g.set)
	if err != nil {
		return nil, err
	}
	subjects := g.set.itemSubjects(key.SubjectKey)
	return slices.DeleteFunc(all, func(i dayItem) bool {
		return i.Item.Day != day || !slices.Contains(subjects, i.Item.SubjectKey)
	}), nil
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
	res := g.Job.Run(ctx, day, []contracts.ExpectedKey{key})
	// The data is stored: the items are written also when the run was cut.
	if err := g.settle(context.WithoutCancel(ctx), items, res, ctx.Err() != nil); err != nil {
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
	switch {
	case len(run) > 0 && !held:
		return run, nil, l.markRunning(ctx, run, runner.RulesOf(g.Job).RunBound)
	case done:
		return nil, &contracts.JobResult{Returned: 1, Usable: 1}, nil
	case waits:
		return nil, &contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: " + g.ID() + " waits",
			waits: true}}, nil
	}
	return nil, &contracts.JobResult{Err: ledgerError{kind: contracts.NoValue, text: "work ledger: no value to ask for"}}, nil
}

// settle judges the items of a run by what is stored and how it ended, then brings up the other account jobs, whose
// items the run may have filled (a statement fills a snapshot).
func (g dayGate) settle(ctx context.Context, items []workitem.Item, res contracts.JobResult, cut bool) error {
	l := g.ledger
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	var errs []error
	for i, it := range items {
		has, err := g.set.obtained(ctx, it.Day, it.SubjectKey)
		errs = append(errs, err)
		facts := workitem.Facts{Now: now, Waits: g.set.waits, Cutoff: g.set.cutoff(it.Day),
			HasValue: has || (g.set.ranIsDone && !cut && res.Err == nil)}
		if !facts.HasValue {
			facts.Outcome, facts.Reply = outcomeOfRun(res, cut)
			// An answer without the data is "not ready yet", tried again as any failure.
			if facts.Outcome == workitem.OutcomeNoData {
				facts.Outcome, facts.Reply = workitem.OutcomeFailed, strings.TrimSpace("not ready: no data of the day "+facts.Reply)
			}
		}
		items[i] = workitem.Decide(it, facts).Item
		if items[i].NextTryAt.After(now) {
			l.wakeAt(items[i].NextTryAt)
		}
	}
	errs = append(errs, l.update(ctx, items))
	// What waited for this run is asked for at the next turn.
	if slices.ContainsFunc(l.daySets(), func(s *daySet) bool { return s.after == g.set.job }) {
		l.wakeAt(now)
	}
	for _, other := range l.daySets() {
		if other.job != g.set.job {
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
				Reply: "request refused: " + reason, Waits: s.waits, Cutoff: s.cutoff(day)}).Item)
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
