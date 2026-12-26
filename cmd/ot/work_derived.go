package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the derived jobs of the work ledger (option_candidates, book_risk,
// data_check, recon_bars). Each object of a day is one item, computed once when its inputs are there and again only
// when one of them settles anew.

// derivedItems starts the ledger dataset of the items of a derived job; the job id follows it, so that the instance of
// each market has items of its own.
const derivedItems = "derived."

// derivedJobs are the derived jobs by base id, with the jobs whose items of the day each reads when its own manifest
// does not say (recon_bars reads the bars).
var derivedJobs = map[string][]string{
	jobOptionCandidates: nil, jobBookRisk: nil, "data_check": nil, "recon_bars": {"bars_refresh"},
}

// derivedSet is one derived job of the ledger.
type derivedSet struct {
	job contracts.Job
	// slot gives the time the items of a session are due.
	slot     daySet
	calendar string
	// after are the jobs whose items of the day are inputs of every item, for a job that declares no inputs.
	after []string
}

func (s *derivedSet) dataset() string { return derivedItems + s.job.ID() }

// derivedSetFor is the set of a derived job, false for any other job.
func derivedSetFor(job contracts.Job) (*derivedSet, bool) {
	reads, ok := derivedJobs[baseIDOf(job.ID())]
	if !ok {
		return nil, false
	}
	rules := runner.RulesOf(job)
	zone := time.UTC
	if z, err := time.LoadLocation(rules.Zone); err == nil {
		zone = z
	}
	after := rules.After
	if len(after) == 0 {
		_, market, _ := strings.Cut(job.ID(), baseIDOf(job.ID()))
		for _, r := range reads {
			after = append(after, r+market)
		}
	}
	return &derivedSet{job: job, calendar: rules.Calendar, after: after,
		slot: daySet{anchor: rules.Anchor, offset: rules.Offset, zone: zone}}, true
}

func (l *workLedger) putDerived(s *derivedSet) {
	l.state.Lock()
	defer l.state.Unlock()
	l.derived = append(slices.DeleteFunc(slices.Clone(l.derived),
		func(o *derivedSet) bool { return o.job.ID() == s.job.ID() }), s)
}

func (l *workLedger) derivedSets() []*derivedSet {
	l.state.Lock()
	defer l.state.Unlock()
	return l.derived
}

func (l *workLedger) derivedOf(job string) (*derivedSet, bool) {
	sets := l.derivedSets()
	i := slices.IndexFunc(sets, func(s *derivedSet) bool { return s.job.ID() == job })
	if i < 0 {
		return nil, false
	}
	return sets[i], true
}

// inputDatasets are the ledger datasets of the jobs.
func (l *workLedger) inputDatasets(jobs []string) []string {
	var out []string
	for _, job := range jobs {
		if s, ok := l.derivedOf(job); ok {
			out = append(out, s.dataset())
		}
		if s, ok := l.daySetOf(job); ok {
			out = append(out, s.dataset)
		}
		if s, ok := l.setOf(job); ok {
			out = append(out, s.dataset)
		}
	}
	return out
}

// reads reports whether the item of subject reads the input item: one the job declares, or else any item of the jobs
// it follows.
func (l *workLedger) reads(s *derivedSet, day contracts.Day, subject string, input workitem.Key) bool {
	if input.Day != day {
		return false
	}
	key := contracts.ExpectedKey{DatasetID: s.dataset(), SubjectKey: subject}
	if d, ok := s.job.(interface {
		Inputs(contracts.ExpectedKey) []contracts.ExpectedKey
	}); ok {
		return slices.Contains(d.Inputs(key), contracts.ExpectedKey{DatasetID: input.DatasetID, SubjectKey: input.SubjectKey})
	}
	return slices.Contains(l.inputDatasets(s.after), input.DatasetID)
}

// inputsThere reports whether no input of the item is still open. One that is given up is all there will be, and one
// without an item is not waited for.
func (l *workLedger) inputsThere(ctx context.Context, s *derivedSet, day contracts.Day, subject string) (bool, error) {
	open, err := l.items.Due(ctx, farFuture, openLimit)
	if err != nil {
		return false, fmt.Errorf("read the open work items: %w", err)
	}
	return !slices.ContainsFunc(open, func(it workitem.Item) bool { return l.reads(s, day, subject, it.Key) }), nil
}

// inputEnded says the ledger will ask no more for the item: what there is of it is all a derived item can read.
func inputEnded(it workitem.Item) bool { return inputSettled(it) || it.State == workitem.StateGivenUp }

// reopenDerived frees the derived items that wait for one of the ended inputs. With again, the inputs have new content:
// a computed item that reads one is due again, and a running one is noted, so that settle keeps it due. The caller
// holds mu.
func (l *workLedger) reopenDerived(ctx context.Context, ended map[workitem.Key]bool, again bool) error {
	now := l.host.clk.Now().UTC()
	for _, s := range l.derivedSets() {
		for input := range ended {
			keys, err := l.planOf(ctx, s.job, input.Day)
			if err != nil {
				return err
			}
			for _, k := range keys {
				if !l.reads(s, input.Day, k.SubjectKey, input) {
					continue
				}
				it, found, err := l.items.Get(ctx, workitem.Key{DatasetID: s.dataset(), SubjectKey: k.SubjectKey, Day: input.Day})
				if err != nil {
					return fmt.Errorf("read the work item: %w", err)
				}
				if found && again && it.State == workitem.StateRunning {
					l.noteReopened(it.Key)
				}
				computed := again && it.State == workitem.StateDone
				if !found || (!computed && !it.NextTryAt.Equal(waitingAt)) {
					continue
				}
				it.State, it.Attempts, it.NextTryAt = workitem.StatePending, 0, now
				if err := l.put(ctx, it, true); err != nil {
					return err
				}
				l.wakeAt(now)
			}
		}
	}
	return nil
}

// derivedItem returns the item of subject, adding it due at the slot of the day when it is not stored. The caller
// holds mu.
func (l *workLedger) derivedItem(ctx context.Context, s *derivedSet, day contracts.Day, subject string,
) (workitem.Item, error) {
	key := workitem.Key{DatasetID: s.dataset(), SubjectKey: subject, Day: day}
	it, found, err := l.items.Get(ctx, key)
	if err != nil {
		return it, fmt.Errorf("read the work item of %s: %w", s.job.ID(), err)
	}
	if found {
		return it, nil
	}
	due := l.host.clk.Now().UTC()
	sess, err := l.read.session(ctx, s.calendar, day)
	if err != nil {
		return it, err
	}
	if sess.IsSession {
		due = s.slot.slot(sess, day).UTC()
	}
	it = workitem.Item{Key: key, State: workitem.StatePending, NextTryAt: due}
	if _, err := l.items.Insert(ctx, []workitem.Item{it}); err != nil {
		return it, fmt.Errorf("add the work item of %s: %w", s.job.ID(), err)
	}
	return it, nil
}

// judgeDerived says whether the item of subject may run now; an item whose input is not there is parked without a
// time, and the input that settles frees it. The caller holds mu.
func (l *workLedger) judgeDerived(ctx context.Context, s *derivedSet, day contracts.Day, subject string,
) (workitem.Verdict, error) {
	it, err := l.derivedItem(ctx, s, day, subject)
	if err != nil {
		return workitem.Verdict{}, err
	}
	v := workitem.Decide(it, workitem.Facts{Now: l.host.clk.Now().UTC()})
	if !v.Run {
		return v, nil
	}
	ready, err := l.inputsThere(ctx, s, day, subject)
	if err != nil || ready {
		return v, err
	}
	v.Run, v.Item.State, v.Item.NextTryAt = false, workitem.StatePending, waitingAt
	return v, l.put(ctx, v.Item, true)
}

// derivedGate is a derived job behind the ledger.
type derivedGate struct {
	contracts.Job
	ledger *workLedger
	set    *derivedSet
}

var _ runner.Ledgered = derivedGate{}

// Rules are the rules of the job without the jobs it follows: its inputs say when it runs.
func (g derivedGate) Rules() runner.JobRules {
	r := runner.RulesOf(g.Job)
	r.After = nil
	return r
}

// LedgerCheck shares nothing: the items are few.
func (g derivedGate) LedgerCheck(ctx context.Context) context.Context { return ctx }

// LedgerVerdict says whether a run of the key may start.
func (g derivedGate) LedgerVerdict(ctx context.Context, day contracts.Day, key contracts.ExpectedKey,
) (runner.LedgerVerdict, error) {
	g.ledger.mu.Lock()
	defer g.ledger.mu.Unlock()
	v, err := g.ledger.judgeDerived(ctx, g.set, day, key.SubjectKey)
	if err != nil {
		return runner.LedgerVerdict{}, err
	}
	it := v.Item
	switch {
	case v.Run:
		return runner.LedgerVerdict{State: runner.LedgerRun}, nil
	case v.Done || it.State == workitem.StateGivenUp:
		return runner.LedgerVerdict{State: runner.LedgerSettled}, nil
	case it.State == workitem.StateRunning:
		return laterAt(it.Deadline), nil
	case it.NextTryAt.Equal(waitingAt):
		return runner.LedgerVerdict{State: runner.LedgerWaiting}, nil
	}
	return laterAt(it.NextTryAt), nil
}

// Run computes, in one run of the job, the named objects and every other one of the day that is due: a run of the job
// writes all of them at once. A run the owner forced computes the named ones alone.
func (g derivedGate) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	l := g.ledger
	// Taken before the items are judged: settle keeps due what an input reopens after it.
	since := l.mark()
	items, run, err := g.admit(ctx, day, keys)
	if err != nil {
		l.host.workWarn("work ledger not read, run not started", err)
		return contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: not read"}}
	}
	if len(run) == 0 {
		if slices.ContainsFunc(items, func(it workitem.Item) bool { return it.State != workitem.StateDone }) {
			return contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: " + g.ID() + " waits", waits: true}}
		}
		return contracts.JobResult{Returned: len(keys), Usable: len(keys)}
	}
	res := g.Job.Run(ctx, day, run)
	// The rows are stored: the items are written also when the run was cut.
	if err := g.settle(context.WithoutCancel(ctx), day, run, res, ctx.Err() != nil, since); err != nil {
		l.host.workWarn("work ledger not written", err)
	}
	return res
}

// admit returns the items of the named keys and the keys to run, whose items it marks as running.
func (g derivedGate) admit(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey,
) (named []workitem.Item, run []contracts.ExpectedKey, err error) {
	l := g.ledger
	manual := ctx.Value(manualRunKey{}) != nil
	planned := keys
	if !manual {
		if planned, err = l.planOf(ctx, g.Job, day); err != nil {
			return nil, nil, err
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var running []workitem.Item
	for _, k := range planned {
		if !slices.Contains(keys, k) {
			// Another object joins only with an item of its own that is due.
			_, found, err := l.items.Get(ctx, workitem.Key{DatasetID: g.set.dataset(), SubjectKey: k.SubjectKey, Day: day})
			if err != nil {
				return nil, nil, fmt.Errorf("read the work item of %s: %w", g.ID(), err)
			}
			if !found {
				continue
			}
		}
		v, err := l.judgeDerived(ctx, g.set, day, k.SubjectKey)
		if err != nil {
			return nil, nil, err
		}
		if slices.Contains(keys, k) {
			named = append(named, v.Item)
		}
		if v.Run || manual {
			run, running = append(run, k), append(running, v.Item)
		}
	}
	// A run that was asked for nothing due runs nothing else either.
	if !slices.ContainsFunc(run, func(k contracts.ExpectedKey) bool { return slices.Contains(keys, k) }) {
		return named, nil, nil
	}
	return named, run, l.markRunning(ctx, running, runner.RulesOf(g.Job).RunBound)
}

// settle ends the items of a run: done, or tried again as the rules of the ledger say. One whose input settled after
// since is due again at once: the run may not have read it.
func (g derivedGate) settle(ctx context.Context, day contracts.Day, run []contracts.ExpectedKey, res contracts.JobResult,
	cut bool, since uint64,
) error {
	l := g.ledger
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	facts := workitem.Facts{Now: now, HasValue: res.Err == nil && !cut}
	if !facts.HasValue {
		facts.Outcome, facts.Reply = outcomeOfRun(res, cut)
	}
	var changed []workitem.Item
	for _, k := range run {
		it, found, err := l.items.Get(ctx, workitem.Key{DatasetID: g.set.dataset(), SubjectKey: k.SubjectKey, Day: day})
		if err != nil {
			return fmt.Errorf("read the work item: %w", err)
		}
		if found {
			v := workitem.Decide(it, facts)
			if l.reopened[it.Key] > since && inputEnded(v.Item) {
				v.Item.State, v.Item.Attempts, v.Item.NextTryAt = workitem.StatePending, 0, now
				l.wakeAt(now)
			}
			changed = append(changed, v.Item)
			if v.Item.NextTryAt.After(now) {
				l.wakeAt(v.Item.NextTryAt)
			}
		}
	}
	return l.update(ctx, changed)
}
