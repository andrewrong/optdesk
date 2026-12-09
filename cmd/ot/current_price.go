package main

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// spotRowReader reads the spot price cache row of an instrument (barpg.Store.SpotPrice).
type spotRowReader interface {
	SpotPrice(ctx context.Context, instrumentID int64) (contracts.SpotPrice, bool, error)
}

// spotCacheOf reads the cache through the instrument id of a symbol.
type spotCacheOf struct {
	idOf func(ctx context.Context, symbol string) (int64, bool, error)
	rows spotRowReader
}

func (c spotCacheOf) CachedSpot(ctx context.Context, symbol string) (shared.CachedSpot, bool, error) {
	id, ok, err := c.idOf(ctx, symbol)
	if err != nil || !ok {
		return shared.CachedSpot{}, false, err
	}
	r, ok, err := c.rows.SpotPrice(ctx, id)
	if err != nil || !ok {
		return shared.CachedSpot{}, false, err
	}
	return shared.CachedSpot{Price: strconv.FormatFloat(r.Price, 'f', -1, 64), ReceivedAt: r.ReceivedAt}, true, nil
}

// marketClockOf answers the market state of a symbol from the calendar of its market. The sessions are keyed by
// the market-zone day, which is within a day of the UTC day, so the days around now are scanned.
type marketClockOf struct {
	cal        clock.Calendar
	calendarOf func(ctx context.Context, symbol string) (string, error)
}

func (m marketClockOf) MarketState(ctx context.Context, symbol string, now time.Time) (shared.MarketState, error) {
	id, err := m.calendarOf(ctx, symbol)
	if err != nil {
		return shared.MarketState{}, err
	}
	var st shared.MarketState
	for back := -1; back <= 3; back++ {
		day := contracts.Day(now.AddDate(0, 0, -back).UTC().Format(time.DateOnly))
		s, err := m.cal.Session(ctx, id, day)
		if err != nil {
			return shared.MarketState{}, fmt.Errorf("session of %s on %s: %w", id, day, err)
		}
		if !s.IsSession {
			continue
		}
		if !now.Before(s.OpenAt) && now.Before(s.CloseAt) {
			st.InSession = true
		}
		if !s.CloseAt.After(now) && s.CloseAt.After(st.LastClose) {
			st.LastClose = s.CloseAt
		}
	}
	return st, nil
}

// newCurrentPrice is the one current price reader of the site: every page that shows a current price reads it.
func newCurrentPrice(idOf func(context.Context, string) (int64, bool, error), rows spotRowReader, cal clock.Calendar,
	calendarOf func(context.Context, string) (string, error), clk clock.Clock) shared.PriceReader {
	return shared.PriceReader{
		Cache:  spotCacheOf{idOf: idOf, rows: rows},
		Market: marketClockOf{cal: cal, calendarOf: calendarOf},
		Now:    clk.Now,
	}
}

// companiesSpot is the Spot function of companies_page over the one reader; the Day is the UTC day of the price.
func companiesSpot(r shared.PriceReader) func(context.Context, string, contracts.Day) (shared.Spot, bool, error) {
	return func(ctx context.Context, symbol string, _ contracts.Day) (shared.Spot, bool, error) {
		p, ok, err := r.Current(ctx, symbol)
		if err != nil || !ok {
			return shared.Spot{}, false, err
		}
		return shared.Spot{Price: p.Price, Day: contracts.Day(p.At.UTC().Format(time.DateOnly)), At: p.At, Stale: p.Stale}, true, nil
	}
}

// sitePrice builds the current price reader of the site from its readers; nil when the cache reader, the session
// days, the calendar or the instrument ids are missing, so the pages show no price rather than another source.
func sitePrice(a *app, rd siteReaders, now func() time.Time) *shared.PriceReader {
	rows, ok := rd.bars.(spotRowReader)
	if !ok || rd.sessions == nil || a.deps.newCalendar == nil || rd.catalog == nil || rd.names == nil {
		return nil
	}
	stocks, _ := siteReaderOf[market_state_page.StockIDReader](rd, siteMarketStateIDsKey)
	res := &symbolIDs{catalog: rd.catalog, names: rd.names, stocks: stocks}
	p := newCurrentPrice(res.ID, rows, a.deps.newCalendar(rd.sessions), calendarOfSymbol(rd.underlying), nowFunc(now))
	return &p
}

type nowFunc func() time.Time

func (f nowFunc) Now() time.Time { return f() }

// calendarOfSymbol maps a symbol to the calendar of its market through the stored underlying list.
func calendarOfSymbol(r underlying.Reader) func(context.Context, string) (string, error) {
	return func(ctx context.Context, symbol string) (string, error) {
		if r == nil {
			return "", fmt.Errorf("no underlying list for %s", symbol)
		}
		rows, err := r.Current(ctx)
		if err != nil {
			return "", fmt.Errorf("read underlying list: %w", err)
		}
		for _, u := range rows {
			if u.Symbol == symbol {
				if id := instrumentclass.CalendarOfMarket(instrumentclass.Market(u.Market)); id != "" {
					return id, nil
				}
			}
		}
		return "", fmt.Errorf("no market calendar for %s", symbol)
	}
}
