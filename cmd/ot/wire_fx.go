package main

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// Design: R-optdesk-187. The exchange rate is data of every market: fx_refresh and fx_intraday are one job each and
// follow the union of fxCalendars (market_instances.go).

// fxRefresh builds fx_refresh over the broker, the history client and the bar store.
func (f jobFactory) fxRefresh(b broker.Broker, h broker.HistoryClient) (contracts.Job, error) {
	j, err := f.d.newFxRefresh(b, h, barsConIDs(f.bars, f.inst), f.bars, f.clk)
	if err != nil {
		return nil, fmt.Errorf("build fx_refresh job failed: %w", err)
	}
	if j, err = f.fxCalendars(j); err != nil {
		return nil, err
	}
	if err := fxrefresh.WithSourceOrder(j, f.order); err != nil {
		return nil, fmt.Errorf("build fx_refresh job failed: %w", err)
	}
	return withFxSecondary(j, f.src, f.order), nil
}

// fxCalendars makes the fx job j follow the union of fxCalendars. A deps without the hook, or a factory without a
// calendar, leaves j as built.
func (f jobFactory) fxCalendars(j contracts.Job) (contracts.Job, error) {
	if f.d.withFxCalendars == nil || f.cal == nil {
		return j, nil
	}
	out, err := f.d.withFxCalendars(j, f.cal, fxCalendars)
	if err != nil {
		return nil, fmt.Errorf("build %s job failed: %w", j.ID(), err)
	}
	return out, nil
}

// fxIntraday builds fx_intraday over the broker and the bar store (its intraday upsert).
func (f jobFactory) fxIntraday(b broker.Broker) (contracts.Job, error) {
	w, ok := f.bars.(bar.FxRateIntradayUpserter)
	if !ok {
		return nil, fmt.Errorf("build fx_intraday job failed: the bar store has no intraday upsert")
	}
	j, err := f.d.newFxIntraday(b, withConIDs(w, f.inst), f.clk)
	if err != nil {
		return nil, fmt.Errorf("build fx_intraday job failed: %w", err)
	}
	return f.fxCalendars(j)
}
