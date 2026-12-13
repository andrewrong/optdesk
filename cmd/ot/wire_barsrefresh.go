package main

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// barsRefresh builds bars_refresh over the broker, the history client, the instrument store opened for option_eod,
// the bar store and the bars names of the stored list.
// The job is the instance of market m (market_instances.go): it plans only the keys of its calendar.
func (f jobFactory) barsRefresh(b broker.Broker, h broker.HistoryClient, m shared.Market) (contracts.Job, error) {
	return f.listed(groupBars, func(entries []jobs.WatchEntry) (contracts.Job, error) {
		j, err := f.d.newBarsRefresh(b, h, f.inst, f.bars, f.bars, entries, f.clk)
		if err != nil {
			return nil, fmt.Errorf("build bars_refresh job failed: %w", err)
		}
		if j, err = forMarket(f.d.withBarsMarket, j, m); err != nil {
			return nil, err
		}
		barsrefresh.WithSourceOrder(j, f.order)
		return f.withBarsPresence(f.withBarsFallback(j)), nil
	})
}
