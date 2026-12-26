package main

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/computefigures"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the computed items of the work ledger. Every figure compute_figures
// computes, in every market, is one item of dataset readings.reading; the job asks the ledger before it computes one,
// whatever path started the run.

const jobCompute = "compute_figures"

// computedJob is compute_figures with the ledger on the context of its runs.
type computedJob struct{ gatedJob }

// Run runs the job under the ledger, one figure at a time: each is judged against what settled since its own start.
func (c computedJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	var out contracts.JobResult
	for _, k := range keys {
		res := c.runFigure(ctx, day, k)
		out.Returned += res.Returned
		out.Usable += res.Usable
		if res.Err != nil && (out.Err == nil || (out.Err.Kind() != contracts.Retryable && res.Err.Kind() == contracts.Retryable)) {
			out.Err = res.Err
		}
	}
	return out
}

// inputLedger is the ledger of the run of a figure that started at the mark since.
func (c computedJob) inputLedger(since uint64) computefigures.InputLedger {
	return computefigures.InputLedger{
		Judge:    func(ctx context.Context, ask computefigures.LedgerAsk) (bool, error) { return c.ledger.judge(ctx, ask) },
		Computed: func(ctx context.Context, ask computefigures.LedgerAsk) error { return c.ledger.computedAs(ctx, ask) },
		ConfirmedNone: func(ctx context.Context, day contracts.Day, in contracts.ExpectedKey) (bool, error) {
			return c.ledger.confirmedNone(ctx, day, in, since)
		},
	}
}

// runFigure runs one figure. One whose gates are not there is not run, and one the job says waits for an input is
// parked: neither gets a time to try again.
func (c computedJob) runFigure(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) contracts.JobResult {
	l := c.ledger
	since := l.mark()
	ready, err := l.gatesReady(ctx, c.Job, day, key, nil)
	res := contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: the figure waits for its input", waits: true}}
	if err == nil && ready {
		res = c.Job.Run(computefigures.WithInputLedger(ctx, c.inputLedger(since)), day, []contracts.ExpectedKey{key})
	}
	if missing, ok := res.Err.(contracts.MissingInputError); err == nil && ok && missing.MissingInput() {
		err = l.park(ctx, c.Job, day, key, since)
	}
	if err != nil {
		l.host.workWarn("work ledger not written", err)
		return contracts.JobResult{Err: ledgerError{kind: contracts.Retryable, text: "work ledger: not written"}}
	}
	return res
}

// computedPostJob is a computedJob whose job has a postcondition, which it forwards.
type computedPostJob struct {
	computedJob
	runner.Postcondition
}

// computed wraps a compute_figures job.
func (l *workLedger) computed(j contracts.Job) contracts.Job {
	c := computedJob{gatedJob{Job: j, ledger: l}}
	if pc, ok := j.(runner.Postcondition); ok {
		return computedPostJob{computedJob: c, Postcondition: pc}
	}
	return c
}

func itemKeyOf(ask computefigures.LedgerAsk) workitem.Key {
	return workitem.Key{DatasetID: ask.Key.DatasetID, SubjectKey: ask.Key.SubjectKey, Day: ask.Day}
}

// judge says whether the figure is to be computed. A figure without an item that already has a value is taken over:
// it is done for the inputs it has now. A figure asked for again with the inputs it was computed from is blocked.
func (l *workLedger) judge(ctx context.Context, ask computefigures.LedgerAsk) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	it, found, err := l.items.Get(ctx, itemKeyOf(ask))
	if err != nil {
		return false, fmt.Errorf("read the work item: %w", err)
	}
	if !found {
		it = workitem.Item{Key: itemKeyOf(ask), State: workitem.StatePending, NextTryAt: now}
	}
	same := it.InputHash == ask.Hash && it.FormulaVersion == ask.Version
	switch {
	case !ask.Stored:
		// Without a reading, or with one that has to say something else now, nothing counts as computed.
		it.InputHash = ""
	case it.State == workitem.StateDone && same:
		if ask.Asked && l.host.log != nil {
			l.host.log.Warn("compute asked again for the same input, blocked", "component", "ot", "day", string(ask.Day),
				"dataset", ask.Key.DatasetID, "subject", ask.Key.SubjectKey)
		}
		return false, nil
	}
	v := workitem.Decide(it, workitem.Facts{Now: now, InputHash: ask.Hash, FormulaVersion: ask.Version,
		HasValue: ask.Made || (!found && ask.HasValue)})
	if !v.Done {
		return true, nil
	}
	return false, l.put(ctx, v.Item, found)
}

// computedAs records the item as done for the inputs of ask.
func (l *workLedger) computedAs(ctx context.Context, ask computefigures.LedgerAsk) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	// The reading is stored: the item is written also when the run was cut.
	ctx = context.WithoutCancel(ctx)
	it, found, err := l.items.Get(ctx, itemKeyOf(ask))
	if err != nil {
		return fmt.Errorf("read the work item: %w", err)
	}
	if !found {
		it = workitem.Item{Key: itemKeyOf(ask), State: workitem.StatePending, NextTryAt: now}
	}
	it.Attempts = 0
	v := workitem.Decide(it, workitem.Facts{Now: now, InputHash: ask.Hash, FormulaVersion: ask.Version, HasValue: true})
	if err := l.release(ctx, map[workitem.Key]bool{v.Item.Key: true}); err != nil {
		return err
	}
	return l.put(ctx, v.Item, found)
}

// put stores an item, new when not stored yet. The caller holds mu.
func (l *workLedger) put(ctx context.Context, it workitem.Item, stored bool) error {
	if inputEnded(it) {
		if err := l.reopenDerived(ctx, map[workitem.Key]bool{it.Key: true}, false); err != nil {
			return err
		}
	}
	var err error
	if stored {
		err = l.items.Update(ctx, []workitem.Item{it})
	} else {
		_, err = l.items.Insert(ctx, []workitem.Item{it})
	}
	if err != nil {
		return fmt.Errorf("store the work item: %w", err)
	}
	return nil
}
