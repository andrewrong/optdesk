package main

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The gate of the work ledger: every run of fred_series and iv_history, whatever path started it, is judged here.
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

// Run runs the keys the ledger allows, one by one, and answers for the others from the ledger. The result carries
// the first error, a Retryable one before any other.
func (g gatedJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	var out contracts.JobResult
	for _, k := range keys {
		res := g.runKey(ctx, day, k)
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
	set     fillSet
	subject string
	day     contracts.Day
	to      contracts.Day   // the newest day the ledger is brought up to
	days    []contracts.Day // the items the run is for
	refresh *workitem.Item  // the planned refresh the run is, nil when it is none
	blocked *contracts.JobResult
}

func (g gatedJob) runKey(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) contracts.JobResult {
	l := g.ledger
	a, err := l.admit(ctx, g, day, key)
	if err != nil {
		l.host.fillWarn("work ledger not read, run not started", err)
		return contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: not read"}}
	}
	if a.blocked != nil {
		if l.host.log != nil {
			l.host.log.Warn("run not allowed by the work ledger, blocked", "component", "ot", "job", g.ID(),
				"day", string(day), "dataset", key.DatasetID, "subject", key.SubjectKey)
		}
		return *a.blocked
	}
	res := g.Job.Run(ctx, day, []contracts.ExpectedKey{key})
	// The data is stored: the items are written also when the run was cut.
	cut := ctx.Err() != nil
	if err := l.settle(context.WithoutCancel(ctx), a, res, cut); err != nil {
		l.host.fillWarn("work ledger not written", err)
	}
	return res
}

// ledgerError is the answer of a blocked run.
type ledgerError struct {
	kind contracts.ErrorKind
	text string
}

func (e ledgerError) Error() string             { return e.text }
func (e ledgerError) Kind() contracts.ErrorKind { return e.kind }

// admit judges a run of key for day and marks the items it runs as running. A run is allowed when an open item it
// fetches may run now, when it is the planned refresh of the day not yet done, or when the owner forced it.
func (l *workLedger) admit(ctx context.Context, g gatedJob, day contracts.Day, key contracts.ExpectedKey) (admission, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	set, ok := l.setOf(g.ID())
	if !ok {
		return admission{}, errors.New("no set of " + g.ID())
	}
	now := l.host.clk.Now().UTC()
	a := admission{set: set, subject: key.SubjectKey, day: day, to: day}
	contracted := set.contracts == nil || slices.Contains(set.subjects, key.SubjectKey)
	if set.contracts == nil {
		closed, err := l.closedDay(ctx, set.calendar, now)
		if err != nil {
			return a, err
		}
		a.to = min(day, closed)
	}
	view := &subjectView{}
	if contracted {
		views, err := l.sync(ctx, set, []string{a.subject}, a.to)
		if err != nil {
			return a, err
		}
		view = views[a.subject]
	}
	rest, err := l.restBefore(ctx, set.calendar, day)
	if err != nil {
		return a, err
	}
	covered := view.covered(rest, day)
	for _, d := range covered {
		if view.open[d].Run {
			a.days = append(a.days, d)
		}
	}
	if set.job == jobFredSeries {
		refresh, err := l.refreshOf(ctx, a.subject, day, contracted, now)
		if err != nil {
			return a, err
		}
		a.refresh = refresh
	}
	manual := ctx.Value(manualRunKey{}) != nil
	if manual {
		a.days = covered
	}
	if !manual && len(a.days) == 0 && a.refresh == nil {
		a.blocked = blockedResult(set, contracted, view, covered, day)
		return a, nil
	}
	deadline := runner.RulesOf(g.Job).RunBound
	if deadline <= 0 {
		deadline = defaultRunBound
	}
	var running []workitem.Item
	for _, d := range a.days {
		it := view.open[d].Item
		it.State, it.Deadline = workitem.StateRunning, now.Add(deadline)
		if it.NextTryAt.IsZero() {
			it.NextTryAt = now
		}
		running = append(running, it)
	}
	return a, l.update(ctx, running)
}

// blockedResult answers a blocked run for the runner: the day has its value, it waits in the ledger, or there is
// none to have.
func blockedResult(set fillSet, contracted bool, view *subjectView, covered []contracts.Day, day contracts.Day,
) *contracts.JobResult {
	switch {
	case view.hasValue(day):
		return &contracts.JobResult{Returned: 1, Usable: 1}
	case !contracted:
		return &contracts.JobResult{}
	case len(covered) > 0:
		return &contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: " + set.job + " waits"}}
	}
	return &contracts.JobResult{Err: ledgerError{kind: contracts.NoValue, text: "work ledger: no value to ask for"}}
}

// refreshOf is the planned refresh of the series for day when it may run, else nil. A series with a contract has one
// only for the day of the clock or later: the holes of earlier days are its items. A series without one has one for
// every run day.
func (l *workLedger) refreshOf(ctx context.Context, series string, day contracts.Day, contracted bool, now time.Time) (*workitem.Item, error) {
	today, err := dayOrDefault(l.host.clk, "")
	if err != nil {
		return nil, err
	}
	if contracted && day < today {
		return nil, nil
	}
	key := workitem.Key{DatasetID: refreshDataset, SubjectKey: series, Day: day}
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

// outcomeOfRun is what a run ended with for a day it brought no value of. An answer without an error and without the
// day is an explicit "no data"; a cut run is no failure of the item.
func outcomeOfRun(res contracts.JobResult, cut bool) (workitem.Outcome, string) {
	if cut {
		return workitem.OutcomeSourceDown, "run cut"
	}
	if res.Err == nil {
		return workitem.OutcomeNoData, ""
	}
	if down, ok := errors.AsType[interface {
		error
		SourceDown() bool
	}](res.Err); ok && down.SourceDown() {
		return workitem.OutcomeSourceDown, res.Err.Error()
	}
	if res.Err.Kind() == contracts.NoValue {
		return workitem.OutcomeNoData, res.Err.Error()
	}
	return workitem.OutcomeFailed, res.Err.Error()
}

// settle judges the items of an allowed run by its result.
func (l *workLedger) settle(ctx context.Context, a admission, res contracts.JobResult, cut bool) error {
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
	}
	for _, it := range changed {
		if it.NextTryAt.After(now) {
			l.wakeAt(it.NextTryAt)
		}
	}
	return l.update(ctx, changed)
}
