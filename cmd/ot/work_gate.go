package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The gate of the work ledger: every run of a job of the ledger, whatever path started it, is judged here.
// A run no open item allows does not reach the source. The data is stored by the job first; then the items are
// judged by what the run ended with.

// defaultRunBound is the deadline of a running item of a job that declares no run bound.
const defaultRunBound = 10 * time.Minute

// manualRunKey marks the context of a run the owner forced by hand: it is not held back.
type manualRunKey struct{}

// gatedJob is a job of the ledger behind its gate.
type gatedJob struct {
	contracts.Job
	ledger *workLedger
}

// Rules are the rules of the job.
func (g gatedJob) Rules() runner.JobRules { return runner.RulesOf(g.Job) }

// TakeRecovered is what the job recovered, nothing for a job that does not say.
func (g gatedJob) TakeRecovered() map[contracts.Day][]contracts.ExpectedKey {
	if t, ok := g.Job.(recoveryTaker); ok {
		return t.TakeRecovered()
	}
	return nil
}

// Inputs are the inputs of the key, none for a job that declares none.
func (g gatedJob) Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey {
	if d, ok := g.Job.(interface {
		Inputs(contracts.ExpectedKey) []contracts.ExpectedKey
	}); ok {
		return d.Inputs(key)
	}
	return nil
}

// Gates are the inputs that hold back a run of the job.
func (g gatedJob) Gates(key contracts.ExpectedKey) []contracts.ExpectedKey {
	return gatesOf(g.Job, key)
}

// Run runs the keys the ledger allows, one by one, and answers for the others from the ledger. The result carries
// the first error, a Retryable one before any other.
func (g gatedJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	return runEach(keys, func(k contracts.ExpectedKey) contracts.JobResult { return g.runKey(ctx, day, k) })
}

// runEach runs the keys one by one and adds up their results.
func runEach(keys []contracts.ExpectedKey, run func(contracts.ExpectedKey) contracts.JobResult) contracts.JobResult {
	var out contracts.JobResult
	for _, k := range keys {
		res := run(k)
		out.Returned += res.Returned
		out.Usable += res.Usable
		if res.Err != nil && (out.Err == nil || (out.Err.Kind() != contracts.Retryable && res.Err.Kind() == contracts.Retryable)) {
			out.Err = res.Err
		}
	}
	return out
}

// admission is a run the gate has allowed or blocked.
type admission struct {
	set     workSet
	subject string
	day     contracts.Day
	to      contracts.Day   // the newest day the ledger is brought up to
	days    []contracts.Day // the items the run is for
	refresh *workitem.Item  // the planned refresh the run is, nil when it is none
	pulls   []workitem.Key  // the whole-history pulls the run is for
	blocked *contracts.JobResult
}

func (g gatedJob) runKey(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) contracts.JobResult {
	l := g.ledger
	a, err := l.admit(ctx, g, day, key)
	if err != nil {
		l.host.workWarn("work ledger not read, run not started", err)
		return contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: not read"}}
	}
	if a.blocked != nil {
		if l.host.log != nil {
			l.host.log.Warn("run not allowed by the work ledger, blocked", "component", "ot", "job", g.ID(),
				"day", string(day), "dataset", key.DatasetID, "subject", key.SubjectKey)
		}
		return *a.blocked
	}
	before, watched := l.values(ctx, a.set, a.subject)
	var split []contracts.Day
	res := g.Job.Run(barsrefresh.OnRefetch(ctx, func(event contracts.Day) { split = append(split, event) }),
		day, []contracts.ExpectedKey{key})
	// The data is stored: the items are written also when the run was cut.
	noteWritten(ctx, a.subject)
	cut := ctx.Err() != nil
	if err := l.settle(context.WithoutCancel(ctx), a, res, cut, split); err != nil {
		l.host.workWarn("work ledger not written", err)
	}
	if watched {
		l.wrote(context.WithoutCancel(ctx), a.set, a.subject, before)
	}
	return res
}

// ledgerError is the answer of a blocked run.
type ledgerError struct {
	kind contracts.ErrorKind
	text string
	// waits is set for a run held back until the source has the data: the ledger's pass asks again.
	waits bool
}

func (e ledgerError) Error() string             { return e.text }
func (e ledgerError) Kind() contracts.ErrorKind { return e.kind }

// MissingInput makes the runner leave a held back key without a retry time (contracts.MissingInputError).
func (e ledgerError) MissingInput() bool { return e.waits }

// admit judges a run of key for day and marks the items it runs as running.
func (l *workLedger) admit(ctx context.Context, g gatedJob, day contracts.Day, key contracts.ExpectedKey) (admission, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, running, err := l.judgeRun(ctx, g, day, key)
	if err != nil || a.blocked != nil {
		return a, err
	}
	return a, l.markRunning(ctx, running, runner.RulesOf(g.Job).RunBound)
}

// judgeRun judges a run of key for day and returns the items it would run. A run is allowed when an open item it
// fetches may run now, when it is the planned refresh of the day not yet done, or when the owner forced it. The caller
// holds mu.
func (l *workLedger) judgeRun(ctx context.Context, g gatedJob, day contracts.Day, key contracts.ExpectedKey,
) (admission, []workitem.Item, error) {
	set, ok := l.setOf(g.ID())
	if !ok {
		return admission{}, nil, errors.New("no set of " + g.ID())
	}
	now := l.host.clk.Now().UTC()
	a := admission{set: set, subject: key.SubjectKey, day: day, to: day}
	contracted := set.contracts == nil || containsSubject(set, key.SubjectKey)
	if set.contracts == nil {
		closed, err := l.closedDay(ctx, set.calendar, now)
		if err != nil {
			return a, nil, err
		}
		a.to = min(day, closed)
	}
	view := &subjectView{}
	if contracted {
		views, err := l.sync(ctx, set, []string{a.subject}, a.to)
		if err != nil {
			return a, nil, err
		}
		view = views[a.subject]
	}
	rest, err := l.restBefore(ctx, set.calendar, day)
	if err != nil {
		return a, nil, err
	}
	covered := view.covered(rest, day)
	for _, d := range covered {
		if view.open[d].Run {
			a.days = append(a.days, d)
		}
	}
	if set.refresh != "" {
		refresh, err := l.refreshOf(ctx, set.refresh, a.subject, day, contracted, now)
		if err != nil {
			return a, nil, err
		}
		a.refresh = refresh
	}
	manual := ctx.Value(manualRunKey{}) != nil
	if manual {
		a.days = covered
	}
	pulls := view.pullsToRun(day, manual)
	for _, it := range pulls {
		a.pulls = append(a.pulls, it.Key)
	}
	if !manual && len(a.days) == 0 && len(a.pulls) == 0 && a.refresh == nil {
		a.blocked = blockedResult(set, contracted, view, covered, day)
		return a, nil, nil
	}
	running := pulls
	for _, d := range a.days {
		running = append(running, view.open[d].Item)
	}
	return a, running, nil
}

// containsSubject reports whether the set names the subject.
func containsSubject(set workSet, subject string) bool { return slices.Contains(set.subjects, subject) }

// pullsToRun are the whole-history pulls a run for day is for: those that may run now, every open one for a run by
// hand. A run for a day before the event of a pull cannot have pulled what the event changed, so it is not for it.
func (v *subjectView) pullsToRun(day contracts.Day, manual bool) []workitem.Item {
	var out []workitem.Item
	for _, p := range v.pulls {
		if p.Item.Day <= day && (p.Run || manual) {
			out = append(out, p.Item)
		}
	}
	return out
}

// markRunning stores the items of a run as running, each to end within bound.
func (l *workLedger) markRunning(ctx context.Context, items []workitem.Item, bound time.Duration) error {
	if bound <= 0 {
		bound = defaultRunBound
	}
	now := l.host.clk.Now().UTC()
	for i := range items {
		items[i].State, items[i].Deadline = workitem.StateRunning, now.Add(bound)
		if items[i].NextTryAt.IsZero() {
			items[i].NextTryAt = now
		}
	}
	return l.update(ctx, items)
}

// blockedResult answers a blocked run for the runner: the day has its value, it waits in the ledger, or there is
// none to have.
func blockedResult(set workSet, contracted bool, view *subjectView, covered []contracts.Day, day contracts.Day,
) *contracts.JobResult {
	switch {
	case view.hasValue(day):
		return &contracts.JobResult{Returned: 1, Usable: 1}
	case !contracted:
		return &contracts.JobResult{}
	case len(covered) > 0 || len(view.pulls) > 0 || (set.history && len(view.valued) == 0):
		return &contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: " + set.job + " waits", waits: true}}
	}
	return &contracts.JobResult{Err: ledgerError{kind: contracts.NoValue, text: "work ledger: no value to ask for"}}
}

// refreshOf is the planned refresh of the subject for day when it may run, else nil. A subject whose days are items has
// one only for the day of the clock or later: the holes of earlier days are its items. A series without a contract
// has one for every run day.
func (l *workLedger) refreshOf(ctx context.Context, dataset, subject string, day contracts.Day, contracted bool, now time.Time) (*workitem.Item, error) {
	today, err := dayOrDefault(l.host.clk, "")
	if err != nil {
		return nil, err
	}
	if contracted && day < today {
		return nil, nil
	}
	key := workitem.Key{DatasetID: dataset, SubjectKey: subject, Day: day}
	if _, err := l.items.Insert(ctx, []workitem.Item{{Key: key, State: workitem.StatePending, NextTryAt: now}}); err != nil {
		return nil, err
	}
	it, found, err := l.items.Get(ctx, key)
	if err != nil || !found {
		return nil, err
	}
	if v := workitem.Decide(it, workitem.Facts{Now: now}); v.Run {
		return &v.Item, nil
	}
	return nil, nil
}

// sourceDownError is an error that may say its source cannot be reached at all.
type sourceDownError interface {
	error
	SourceDown() bool
}

// outcomeOfRun is what a run ended with for a day it brought no value of. An answer without an error and without the
// day is an explicit "no data"; a cut run is no failure of the item.
func outcomeOfRun(res contracts.JobResult, cut bool) (workitem.Outcome, string) {
	if cut {
		return workitem.OutcomeSourceDown, "run cut"
	}
	if res.Err == nil {
		return workitem.OutcomeNoData, ""
	}
	if down, ok := errors.AsType[sourceDownError](res.Err); ok && down.SourceDown() {
		return workitem.OutcomeSourceDown, res.Err.Error()
	}
	if res.Err.Kind() == contracts.NoValue {
		return workitem.OutcomeNoData, res.Err.Error()
	}
	return workitem.OutcomeFailed, res.Err.Error()
}

// settle judges the items of an allowed run by its result.
func (l *workLedger) settle(ctx context.Context, a admission, res contracts.JobResult, cut bool, split []contracts.Day,
) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	outcome, reply := outcomeOfRun(res, cut)
	var changed []workitem.Item
	if a.refresh != nil {
		facts := workitem.Facts{Now: now, Outcome: outcome, Reply: reply}
		// The refresh is done once the source has answered, with or without new values.
		if outcome == workitem.OutcomeNoData {
			facts = workitem.Facts{Now: now, HasValue: true}
		}
		changed = append(changed, workitem.Decide(*a.refresh, facts).Item)
	}
	if a.set.contracts == nil || slices.Contains(a.set.subjects, a.subject) {
		views, err := l.sync(ctx, a.set, []string{a.subject}, a.to)
		if err != nil {
			return err
		}
		view := views[a.subject]
		for _, d := range a.days {
			v, open := view.open[d]
			if !open {
				continue // it has its value
			}
			facts := view.facts(d, now)
			facts.Outcome, facts.Reply = outcome, reply
			changed = append(changed, workitem.Decide(v.Item, facts).Item)
		}
		judged, err := l.judgePulls(ctx, a, split, outcome, reply, res.Err == nil && !cut && len(view.valued) > 0)
		if err != nil {
			return err
		}
		changed = append(changed, judged...)
		// A new stock whose history is given up gets no item for a day: its key of the run's day ends with it.
		if len(view.valued) == 0 && slices.ContainsFunc(judged, settledWithoutValue) {
			key := contracts.ExpectedKey{DatasetID: a.set.dataset, SubjectKey: a.subject}
			if err := l.host.settleKey(ctx, a.day, key); err != nil {
				return err
			}
		}
	}
	for _, it := range changed {
		if it.NextTryAt.After(now) {
			l.wakeAt(it.NextTryAt)
		}
	}
	return l.update(ctx, changed)
}

// judgePulls judges the whole-history pulls of the run: those it was allowed for and those of the splits it found,
// which get their item here. A pull is done once the job ran without an error and the subject has stored days.
func (l *workLedger) judgePulls(ctx context.Context, a admission, split []contracts.Day, outcome workitem.Outcome,
	reply string, pulled bool,
) ([]workitem.Item, error) {
	now := l.host.clk.Now().UTC()
	keys := a.pulls
	for _, day := range split {
		key := workitem.Key{DatasetID: barsHistory, SubjectKey: a.subject, Day: day}
		if _, err := l.items.Insert(ctx, []workitem.Item{{Key: key, State: workitem.StatePending, NextTryAt: now}}); err != nil {
			return nil, fmt.Errorf("add the history item of %s: %w", a.subject, err)
		}
		if !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	var out []workitem.Item
	for _, key := range keys {
		it, found, err := l.items.Get(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("read the history item of %s: %w", a.subject, err)
		}
		if !found || it.State == workitem.StateDone {
			continue
		}
		out = append(out, workitem.Decide(it, workitem.Facts{Now: now, Outcome: outcome, Reply: reply, HasValue: pulled}).Item)
	}
	return out, nil
}
