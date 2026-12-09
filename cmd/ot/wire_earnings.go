package main

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/earningsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/sources/yfinance"
)

// Design: docs/design/ot-wire-split.md#Decisions 2 and 7.

// earnings_refresh is held when a line is missing: wired for the scheduler, left out of run-once and backfill.
func init() {
	// One family per market of earnings_refresh (market_instances.go); the instance after the first takes order 91.
	for i, m := range marketsOf(jobEarningsRefresh) {
		registerJob(earningsFamily(m, 90+i))
	}
}

// earningsFamily is the family of the instance of market m.
func earningsFamily(m shared.Market, order int) jobFamily {
	return jobFamily{
		id: m.ID, order: order,
		startOff: func(cfg runOnceConfig, _ bool) string { return cfg.earningsOff() },
		build: func(_ context.Context, _ *app, jc *jobCtx) (contracts.Job, string, error) {
			j, err := jc.f.earningsRefresh(m)
			return j, jc.cfg.earningsOff(), err
		},
	}
}

// earningsOff is the reason earnings_refresh is left out, or "" when it runs. It names a line, never a value.
func (c runOnceConfig) earningsOff() string {
	switch {
	case c.eventsDSN == "":
		return reasonNoEventsDSN
	case c.alphaKey == "":
		return reasonNoAlphaKey
	}
	return ""
}

// earningsRefresh builds earnings_refresh over the events store, the Alpha Vantage source and the fundamentals names
// of the stored list at each Plan; the J-Quants source is built anew over the JP symbols of those names, so a paused
// JP name is not asked and a new one is. A name the primary source gives no date is asked of yfinance, which asks the
// RefEarningsService of pyside over the socket, lazily (earnings-fallback.md Decision 8).
// The job is the instance of market m (market_instances.go): it plans and fetches only the names and the source of m.
func (f jobFactory) earningsRefresh(m shared.Market) (contracts.Job, error) {
	return f.earningsRefreshVia(newEarningsCall(f.calendarSocket), m)
}

// earningsRefreshVia is earningsRefresh with call as the call of the yfinance fallback.
func (f jobFactory) earningsRefreshVia(call yfinance.EarningsCallFunc, m shared.Market) (contracts.Job, error) {
	mk := func(market string, symbols []string) (sources.EarningsSource, error) {
		return yfinance.NewEarnings(market, call, sources.EarningsConfig{Symbols: symbols})
	}
	return f.listed(groupFundamentals, func(entries []jobs.WatchEntry) (contracts.Job, error) {
		earn := maps.Clone(f.earn)
		if f.jp != nil && m.Takes(instrumentclass.CalendarJP) {
			jq, err := f.jp(jpSymbols(entries))
			if err != nil {
				return nil, err
			}
			earn["JP"] = jq
		}
		j, err := f.d.newEarningsRefresh(earn, f.events, f.events, entries, f.clk, f.d.symbols)
		if err != nil {
			return nil, fmt.Errorf("build earnings_refresh job failed: %w", err)
		}
		if j, err = forMarket(f.d.withEarningsMarket, j, m); err != nil {
			return nil, err
		}
		return earningsrefresh.WithFallback(j, mk), nil
	})
}

// noEventsStore stands in for the events store when OT_PG_DSN_EVENTS is empty: the job is left out, so it is
// never called.
type noEventsStore struct{}

func (noEventsStore) InsertEarningsDate(context.Context, contracts.EarningsDate) error {
	return errors.New(reasonNoEventsDSN)
}

func (noEventsStore) EarningsDates(context.Context, string, contracts.Day, contracts.Day) ([]contracts.EarningsDate, error) {
	return nil, errors.New(reasonNoEventsDSN)
}

func (noEventsStore) Close() error { return nil }
