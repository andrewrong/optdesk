package main

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the ledger asks for no company facts, so their job tells it when it has
// brought facts, or has confirmed there are none: an item of the input for the day of the run.

// factsJob is the fundamentals job with that word to the ledger. It is not a job of the ledger: no run is judged.
type factsJob struct {
	contracts.Job
	ledger *workLedger
}

// Rules are the rules of the job.
func (f factsJob) Rules() runner.JobRules { return runner.RulesOf(f.Job) }

// Inputs are the inputs of the key, none for a job that declares none.
func (f factsJob) Inputs(key contracts.ExpectedKey) []contracts.ExpectedKey {
	return declaredInputs(f.Job, key)
}

// Gates are the inputs that hold back a run of the job.
func (f factsJob) Gates(key contracts.ExpectedKey) []contracts.ExpectedKey {
	return gatesOf(f.Job, key)
}

// Run runs the job, then stores its conclusion and wakes the items that wait for the facts of keys.
func (f factsJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	res := f.Job.Run(ctx, day, keys)
	// A source without facts answers with an empty list and no error. A cancelled run has confirmed nothing.
	none := res.Err != nil && res.Err.Kind() == contracts.NoValue ||
		res.Err == nil && res.Returned == 0 && ctx.Err() == nil
	if none || res.Usable > 0 {
		if err := f.ledger.factsSettled(context.WithoutCancel(ctx), day, keys, none); err != nil {
			f.ledger.host.workWarn("facts not noted in the work ledger", err)
		}
	}
	return res
}

// factsSettled stores what the run of day concluded about the facts of inputs, waited for or not: they are there, or
// with none set confirmed to have no value. A figure computed later reads that from the ledger. It also makes due the
// computed items up to day that wait for one of them; with none set, the inputs are stored for their days too.
func (l *workLedger) factsSettled(ctx context.Context, day contracts.Day, inputs []contracts.ExpectedKey, none bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	open, err := l.items.Due(ctx, farFuture, openLimit)
	if err != nil {
		return fmt.Errorf("read the waiting work items: %w", err)
	}
	state := workitem.StateDone
	if none {
		state = workitem.StateConfirmedNone
	}
	concluded := map[workitem.Key]workitem.State{}
	for _, in := range inputs {
		l.noteMoved(workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey})
		concluded[workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey, Day: day}] = state
	}
	settled := map[workitem.Key]bool{}
	for _, it := range open {
		if !computedItem(it) || !it.NextTryAt.Equal(waitingAt) || it.Day > day {
			continue
		}
		for _, in := range inputs {
			key := workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey, Day: it.Day}
			settled[key] = true
			if none {
				concluded[key] = state
			}
		}
	}
	for key, state := range concluded {
		_, found, err := l.items.Get(ctx, key)
		if err != nil {
			return fmt.Errorf("read the work item: %w", err)
		}
		if err := l.put(ctx, workitem.Item{Key: key, State: state}, found); err != nil {
			return err
		}
	}
	return l.release(ctx, settled)
}
