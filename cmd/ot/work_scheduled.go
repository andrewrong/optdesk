package main

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// Design: docs/contracts/store/workitem.md: the spot prices and the intraday rate run by their schedule alone. They
// keep no item, a slot that failed is not tried or filled again, and no gap is opened for them.

// spotDataset is the dataset of the keys of spot_refresh.
const spotDataset = "obs.spot_price"

// scheduledDataset is the dataset of a job that runs by its schedule alone, false for any other job.
func scheduledDataset(job string) (string, bool) {
	switch {
	case strings.HasPrefix(job, "spot_refresh_"):
		return spotDataset, true
	case job == "fx_intraday":
		return fxDataset, true
	}
	return "", false
}

// slotOnlyJob lets each key run once, inside its own slot.
type slotOnlyJob struct {
	contracts.Job
	clk clock.Clock

	mu sync.Mutex
	// tried are the keys run, by day.
	tried map[contracts.Day]map[contracts.ExpectedKey]bool
}

var _ runner.Ledgered = (*slotOnlyJob)(nil)

// Rules are the rules of the job.
func (j *slotOnlyJob) Rules() runner.JobRules { return runner.RulesOf(j.Job) }

// KeyDueAt is the slot of the key, as the job says.
func (j *slotOnlyJob) KeyDueAt(day, subject string) (time.Time, bool) {
	d, ok := j.Job.(runner.KeyDue)
	if !ok {
		return time.Time{}, false
	}
	return d.KeyDueAt(day, subject)
}

// LedgerCheck shares the reads of the ledger jobs: one of them may answer for all.
func (j *slotOnlyJob) LedgerCheck(ctx context.Context) context.Context { return withSharedViews(ctx) }

// LedgerVerdict lets a key run from its slot to the next one, when it has not run.
func (j *slotOnlyJob) LedgerVerdict(_ context.Context, day contracts.Day, key contracts.ExpectedKey,
) (runner.LedgerVerdict, error) {
	at, ok := j.KeyDueAt(string(day), key.SubjectKey)
	now := j.clk.Now()
	j.mu.Lock()
	tried := j.tried[day][key]
	j.mu.Unlock()
	switch {
	case !ok || tried || !now.Before(at.Add(j.Rules().Every)):
		return runner.LedgerVerdict{State: runner.LedgerSettled}, nil
	case now.Before(at):
		return laterAt(at), nil
	}
	return runner.LedgerVerdict{State: runner.LedgerRun}, nil
}

// Run runs the job and notes its keys as tried.
func (j *slotOnlyJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	j.mu.Lock()
	if j.tried[day] == nil {
		// Only the day that runs is of interest.
		j.tried = map[contracts.Day]map[contracts.ExpectedKey]bool{day: {}}
	}
	for _, k := range keys {
		j.tried[day][k] = true
	}
	j.mu.Unlock()
	return j.Job.Run(ctx, day, keys)
}

// putScheduled records a job that runs by its schedule alone and its dataset.
func (l *workLedger) putScheduled(job, dataset string) {
	l.state.Lock()
	defer l.state.Unlock()
	if l.scheduled == nil {
		l.scheduled = map[string]string{}
	}
	l.scheduled[job] = dataset
}

// scheduledJobRuns reports whether the job runs by its schedule alone, so that no pass asks for it. A nil ledger has
// none.
func (l *workLedger) scheduledJobRuns(job string) bool {
	if l == nil {
		return false
	}
	l.state.Lock()
	defer l.state.Unlock()
	_, ok := l.scheduled[job]
	return ok
}

// scheduledDatasets are the datasets of those jobs.
func (l *workLedger) scheduledDatasets() []string {
	if l == nil {
		return nil
	}
	l.state.Lock()
	defer l.state.Unlock()
	return slices.Collect(maps.Values(l.scheduled))
}
