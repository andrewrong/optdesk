package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the ledger asks for no company facts, so their job tells it when it has
// brought facts, or has confirmed there are none: an item of the input for the day of the run.

// factsDataset is the dataset of the company facts.
const factsDataset = "obs.fundamental_fact"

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

// factsNotToCome says the facts of in, which a figure of day lacks, will not come: the fundamentals job is wired and
// does not plan the company, or it has pulled the company on day or later, so no fact was filed by day. Without the
// job nothing is known, and a failed pull says nothing.
func (l *workLedger) factsNotToCome(ctx context.Context, day contracts.Day, in contracts.ExpectedKey) (bool, error) {
	jobs, _, _ := l.host.current()
	i := slices.IndexFunc(jobs, func(j contracts.Job) bool { return j.ID() == jobFundamentals })
	if i < 0 {
		return false, nil
	}
	keys, err := l.planOf(ctx, jobs[i], day)
	if err != nil {
		return false, err
	}
	if !slices.Contains(keys, in) {
		return true, nil
	}
	// The item of the facts for a day says a run of that day ended with an answer (factsSettled).
	for d, today := day, utcDay(l.host.clk.Now()); d <= today; d = addDays(d, 1) {
		it, found, err := l.items.Get(ctx, workitem.Key{DatasetID: in.DatasetID, SubjectKey: in.SubjectKey, Day: d})
		if err != nil {
			return false, fmt.Errorf("read the work item: %w", err)
		}
		if found && inputSettled(it) {
			return true, nil
		}
	}
	return false, nil
}

// releaseAbsent makes due the computed items that wait for facts which will not come. An item is released once by a
// process: it is done by that run, and one that waits again for another input is left to that input.
func (l *workLedger) releaseAbsent(ctx context.Context, jobs []contracts.Job) error {
	since := l.mark()
	l.mu.Lock()
	open, err := l.items.Due(ctx, farFuture, openLimit)
	open = slices.DeleteFunc(open, func(it workitem.Item) bool {
		return !computedItem(it) || !it.NextTryAt.Equal(waitingAt) || l.released[it.Key]
	})
	l.mu.Unlock()
	if err != nil {
		return fmt.Errorf("read the waiting work items: %w", err)
	}
	var free []workitem.Item
	for _, it := range open {
		absent, err := l.lacksAbsentFacts(ctx, jobs, it)
		if err != nil {
			return err
		}
		if absent {
			free = append(free, it)
		}
	}
	if len(free) == 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.host.clk.Now().UTC()
	var changed []workitem.Item
	for _, it := range free {
		// An item written meanwhile is left as it is.
		if l.reopened[it.Key] > since {
			continue
		}
		current, found, err := l.items.Get(ctx, it.Key)
		if err != nil {
			return fmt.Errorf("read the work item: %w", err)
		}
		if !found || current != it {
			continue
		}
		current.NextTryAt = now
		changed = append(changed, current)
	}
	if err := l.update(ctx, changed); err != nil {
		return err
	}
	// Only once stored: a failed write leaves them for the next pass.
	if l.released == nil {
		l.released = map[workitem.Key]bool{}
	}
	for _, it := range changed {
		l.released[it.Key] = true
	}
	return nil
}

// lacksAbsentFacts reports whether the computed item reads facts that will not come and has all its gates.
func (l *workLedger) lacksAbsentFacts(ctx context.Context, jobs []contracts.Job, it workitem.Item) (bool, error) {
	key := contracts.ExpectedKey{DatasetID: it.DatasetID, SubjectKey: it.SubjectKey}
	for _, job := range jobs {
		keys, err := l.planOf(ctx, job, it.Day)
		if err != nil {
			return false, err
		}
		if !slices.Contains(keys, key) {
			continue
		}
		for _, in := range declaredInputs(job, key) {
			if in.DatasetID != factsDataset {
				continue
			}
			absent, err := l.factsNotToCome(ctx, it.Day, in)
			if err != nil || !absent {
				return false, err
			}
			return l.gatesReady(ctx, job, it.Day, key, nil)
		}
		return false, nil
	}
	return false, nil
}
