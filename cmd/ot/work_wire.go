package main

import (
	"context"
	"slices"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
	"github.com/andrewrong/optdesk/internal/store/workitempg"
)

// Design: docs/contracts/store/workitem.md: the production wiring of the work ledger of fred_series and iv_history.

// extWorkLedger is the key of the deps of the work ledger in extDeps.
const extWorkLedger = "workledger"

// workLedgerDeps are the stores the work ledger opens with the runner line.
type workLedgerDeps struct {
	openWork func(ctx context.Context, dsn string) (workitem.Store, error)
}

func init() {
	extDeps[extWorkLedger] = func() any { return workLedgerDeps{openWork: workitempg.Open} }
}

// startWorkLedger turns on the work ledger of the console host over fred_series and iv_history: its pass, and the gate
// that wrap puts around those jobs. Without a host, a source or one of the stores nothing is turned on, which is
// logged, and the two datasets stay on the catch-up pass. stop releases the stores.
func startWorkLedger(ctx context.Context, a *app, host *consoleHost, cal clock.Calendar, dsn string,
) (wrap func([]contracts.Job) []contracts.Job, stop func()) {
	off := func(jobs []contracts.Job) []contracts.Job { return jobs }
	d, ok := a.deps.ext[extWorkLedger].(workLedgerDeps)
	fill, fillOK := a.deps.ext[extFillPass].(fillPassDeps)
	if !ok || !fillOK || host == nil || cal == nil {
		return off, func() {}
	}
	src, closeSource := fill.openSource(ctx, a, dsn)
	if src == nil {
		return off, closeSource
	}
	fail := func(msg string, err error) (func([]contracts.Job) []contracts.Job, func()) {
		a.log.Warn(msg, "component", "ot", "status", "failed", "err", causeText(err))
		return off, closeSource
	}
	progress, err := fill.openProgress(ctx, dsn)
	if err != nil {
		return fail("work ledger not started: progress store not opened", err)
	}
	items, err := d.openWork(ctx, dsn)
	if err != nil {
		_ = progress.Close()
		return fail("work ledger not started: ledger not opened", err)
	}
	sets := ivFillSets()
	if series, ok := seriesFillSet(a); ok {
		sets = append(sets, series)
	}
	l := &workLedger{host: host, items: items, read: newFillPass(progress, src, cal, sets), sets: sets}
	host.setWork(l)
	wrap = func(jobs []contracts.Job) []contracts.Job {
		out := slices.Clone(jobs)
		for i, j := range out {
			if _, ok := l.setOf(j.ID()); ok {
				out[i] = gatedJob{Job: j, ledger: l}
			}
		}
		return out
	}
	return wrap, func() {
		_ = items.Close()
		_ = progress.Close()
		closeSource()
	}
}
