package reconcile

import (
	"context"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// CheckSlot is the check of a slot of repeated jobs: it plans day alone for the jobs jobIDs, starts through spawn
// the due missing keys of each as ReconcileDetached does, and returns without waiting for them. It walks no other
// day and neither reads the cursor nor writes the expected keys, which a plan of a part of the jobs would cut.
func (r *reconciler) CheckSlot(ctx context.Context, day contracts.Day, jobIDs []string, spawn runner.Spawn) (err error) {
	ctx, release, err := r.holdLease(r.ledgerCheck(ctx), owner)
	if err != nil {
		return err
	}
	defer release(&err)

	_, sessionsByDay, err := r.walk(ctx, "", day)
	if err != nil {
		return err
	}
	sess, ok := sessionsByDay[day]
	if !ok {
		return nil
	}
	pr := *r
	pr.jobs = r.jobsAround(jobIDs, nil)
	p, err := pr.plan(ctx, day, sess)
	if err != nil {
		return err
	}
	closes, err := r.putWindows(ctx, p, sess)
	if err != nil {
		return err
	}
	present, err := r.presentFor(ctx, day, p, p.keys)
	if err != nil {
		return err
	}
	due, _ := dueJobsOf(p, present)
	due.order = slices.DeleteFunc(due.order, func(j contracts.Job) bool { return !slices.Contains(jobIDs, j.ID()) })
	dc := newDayCtx(day, p, sess, false)
	launched := make(chan struct{})
	defer close(launched)
	r.launch(ctx, dc, due, closes, keepOpen(dc, launched, spawn))
	return nil
}

// keepOpen is spawn with runs that return only when the dependents they triggered have: the context of a spawned
// run ends with it. The dependents are counted by dc alone, so a run waits for every run of the pass first, after
// which only a dependent adds another.
func keepOpen(dc *dayCtx, launched <-chan struct{}, spawn runner.Spawn) runner.Spawn {
	var runs sync.WaitGroup
	return func(jobID string, run func(ctx context.Context)) {
		runs.Add(1)
		spawn(jobID, func(ctx context.Context) {
			func() {
				defer runs.Done() // a run that panics holds no other one
				run(ctx)
			}()
			<-launched
			runs.Wait()
			dc.wg.Wait()
		})
	}
}

// jobsAround are the jobs ids, those that run after them, and the upstreams and the input jobs (feeds, by job
// id) of all of these: what the runs of ids and the dependents they trigger need in the plan of the day. The
// order is that of r.jobs.
func (r *reconciler) jobsAround(ids []string, feeds map[string]map[string]bool) []contracts.Job {
	in := map[string]bool{}
	for _, id := range ids {
		in[id] = true
	}
	grow := func(add func(j contracts.Job, after []string)) {
		for n := -1; n != len(in); {
			n = len(in)
			for _, j := range r.jobs {
				add(j, runner.RulesOf(j).After)
			}
		}
	}
	grow(func(j contracts.Job, after []string) { // downstream
		if slices.ContainsFunc(after, func(up string) bool { return in[up] }) {
			in[j.ID()] = true
		}
	})
	grow(func(j contracts.Job, after []string) { // upstream and input
		if !in[j.ID()] {
			return
		}
		for _, up := range after {
			in[up] = true
		}
		for from := range feeds[j.ID()] {
			in[from] = true
		}
	})
	return slices.DeleteFunc(slices.Clone(r.jobs), func(j contracts.Job) bool { return !in[j.ID()] })
}
