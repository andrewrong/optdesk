package main

import (
	"context"
	"slices"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
	"github.com/andrewrong/optdesk/internal/store/workitempg"
)

// Design: docs/contracts/store/workitem.md: the production wiring of the work ledger.

// extWorkLedger is the key of the deps of the work ledger in extDeps.
const extWorkLedger = "workledger"

// workLedgerDeps are the stores the work ledger opens with the runner line.
type workLedgerDeps struct {
	openWork   func(ctx context.Context, dsn string) (workitem.Store, error)
	openSource func(ctx context.Context, a *app, dsn string) (observationSource, func())
}

func init() {
	extDeps[extWorkLedger] = func() any { return workLedgerDeps{openWork: workitempg.Open, openSource: startGapSource} }
}

// startWorkLedger turns on the work ledger of the console host over fred_series, iv_history, bars_refresh, fx_refresh,
// compute_figures, the account jobs and the publication jobs: its pass, and the gate that wrap puts around those jobs.
// Without a host, a source or one of the stores nothing is turned on, which is logged, and the datasets stay on the
// catch-up pass; so do the bars and rates when their contracts do not build. stop releases the stores.
func startWorkLedger(ctx context.Context, a *app, host *consoleHost, cal clock.Calendar, dsn string,
) (wrap func([]contracts.Job) []contracts.Job, stop func()) {
	off := func(jobs []contracts.Job) []contracts.Job { return jobs }
	d, ok := a.deps.ext[extWorkLedger].(workLedgerDeps)
	if !ok || host == nil || cal == nil {
		return off, func() {}
	}
	src, closeSource := d.openSource(ctx, a, dsn)
	if src == nil {
		return off, closeSource
	}
	fail := func(msg string, err error) (func([]contracts.Job) []contracts.Job, func()) {
		a.log.Warn(msg, "component", "ot", "status", "failed", "err", causeText(err))
		return off, closeSource
	}
	items, err := d.openWork(ctx, dsn)
	if err != nil {
		return fail("work ledger not started: ledger not opened", err)
	}
	sets := ivSets()
	if series, ok := seriesSet(a); ok {
		sets = append(sets, series)
	}
	if cs, _, err := catchUpContractCalendars(ctx, a.log, cal, pageWatch(a)); err != nil {
		a.log.Warn("bars not filled: contracts not built", "component", "ot", "status", "failed", "err", causeText(err))
	} else {
		sets = append(sets, barSets(cs)...)
	}
	l := &workLedger{host: host, items: items, read: &ledgerReader{obs: src, cal: cal}, sets: sets}
	host.setWork(l)
	wrap = func(jobs []contracts.Job) []contracts.Job {
		out := slices.Clone(jobs)
		for i, j := range out {
			if ds, ok := scheduledDataset(j.ID()); ok {
				l.putScheduled(j.ID(), ds)
				out[i] = &slotOnlyJob{Job: j, clk: l.host.clk}
			} else if set, ok := derivedSetFor(j); ok {
				l.putDerived(set)
				out[i] = derivedGate{Job: j, ledger: l, set: set}
			} else if _, ok := l.setOf(j.ID()); ok {
				out[i] = gatedJob{Job: j, ledger: l}
			} else if baseIDOf(j.ID()) == jobCompute {
				out[i] = l.computed(j)
			} else if set, ok, err := l.setFor(ctx, j); err != nil {
				a.log.Warn("job not on the ledger", "component", "ot", "job", j.ID(), "err", causeText(err))
			} else if ok {
				l.putDaySet(set)
				inner := j
				if set.runs != nil {
					inner = set.runs
				} else if j.ID() == jobFundamentals {
					inner = factsJob{Job: j, ledger: l}
				}
				out[i] = dayGate{Job: inner, ledger: l, set: set}
			}
		}
		return out
	}
	return wrap, func() {
		_ = items.Close()
		closeSource()
	}
}
