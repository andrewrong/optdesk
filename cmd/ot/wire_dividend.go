package main

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/dividend"
)

// Design: docs/design/ot-wire-split.md#Decisions 2 and 7.

func init() {
	// One family per market of dividend_capture (market_instances.go); the instance after the first takes order 41.
	for i, m := range marketsOf(jobDividendCapture) {
		registerJob(dividendFamily(m, 40+i))
	}
}

// dividendFamily is the family of the instance of market m.
func dividendFamily(m shared.Market, order int) jobFamily {
	return jobFamily{
		id: m.ID, order: order,
		build: func(ctx context.Context, a *app, jc *jobCtx) (contracts.Job, string, error) {
			return a.dividendJob(ctx, jc.cfg, jc.f, jc.brokerUp, jc.extra, m)
		},
	}
}

// jobDividendCapture is the id of the dividend_capture job.
const jobDividendCapture = "dividend_capture"

// dividendCapture builds dividend_capture over the reference client, the instrument store opened for option_eod,
// the dividend store and the dividends names of the stored list.
// The job is the instance of market m (market_instances.go): it asks only for the names of m.
func (f jobFactory) dividendCapture(ref broker.ReferenceClient, m shared.Market) (contracts.Job, error) {
	return f.listed(groupDividends, func(entries []jobs.WatchEntry) (contracts.Job, error) {
		j, err := f.d.newDividendCapture(ref, f.inst, f.div, f.div, entries, f.clk)
		if err != nil {
			return nil, fmt.Errorf("build dividend_capture job failed: %w", err)
		}
		return forMarket(f.d.withDividendMarket, j, m)
	})
}

// dividendJob builds dividend_capture beside option_eod with the same broker state. With the broker down at start
// (the option jobs hold the stand-in), or a failed reference dial, the job is held for reasonBrokerDown, so that the
// probe builds it anew once the broker is back. Without the events line it is left out, with one named line, and the
// other jobs run as before. It is nil for a deps without the constructors. The dividend store and the reference
// client are closed by extra. No error holds a DSN or a path.
func (a *app) dividendJob(
	ctx context.Context, cfg runOnceConfig, f *jobFactory, brokerUp bool, extra *closerSet, m shared.Market,
) (contracts.Job, string, error) {
	d := f.d
	if d.newDividendCapture == nil || d.openDividend == nil || d.newReference == nil {
		return nil, "", nil
	}
	if cfg.eventsDSN == "" {
		a.log.Warn("job left out", "component", "ot", "job", m.ID, "status", reasonNoEventsDSN)
		return nil, "", nil
	}
	if !brokerUp {
		return heldDividend(*f, m)
	}
	s, err := d.openDividend(ctx, cfg.eventsDSN)
	if err != nil {
		return nil, "", causef(err, "open dividend store with %s failed", store.DSNEnvEvents)
	}
	extra.addCloser(s)
	f.div = s
	ref, err := d.newReference(ctx, cfg.socketPath, broker.Options{})
	if err != nil {
		return heldDividend(*f, m)
	}
	extra.addCloser(ref)
	j, err := f.dividendCapture(ref, m)
	return j, "", err
}

// heldDividend is the job of a start without IBKR: built over stand-ins, it never runs and only tells the scheduler
// its id and schedule. f is a copy, so the stand-in store reaches no other job.
func heldDividend(f jobFactory, m shared.Market) (contracts.Job, string, error) {
	f.div = heldDividendStore{}
	j, err := f.dividendCapture(heldReference{}, m)
	if err != nil {
		return nil, "", err
	}
	return j, reasonBrokerDown, nil
}

type heldDividendStore struct{ dividend.Store }

type heldReference struct{ broker.ReferenceClient }
