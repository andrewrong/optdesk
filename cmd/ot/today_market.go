package main

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/compute/marketstateapi"
	"github.com/andrewrong/optdesk/internal/compute/sectortrend"
	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/pages/today_page"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

const (
	// The series of the environment block are read this far back, as the market state page reads them.
	todaySeriesDays = 1500
	todaySpreadFrom = contracts.Day("2000-01-01")
	// todayBarDays holds the thirteen weeks of the sector trend.
	todayBarDays = 140
	// todayMove is the observations back of a five-session change.
	todayMove   = 5
	todayMarket = "SPY"
)

// todayMacro reads the series of the five environment rows and computes them with the calculators of the
// market state and liquidity pages.
func todayMacro(a *app, rd siteReaders, day contracts.Day) func(context.Context) (today_page.Macro, error) {
	return func(ctx context.Context) (today_page.Macro, error) {
		var out today_page.Macro
		d, err := time.Parse(time.DateOnly, string(day))
		if err != nil {
			return out, fmt.Errorf("day %q: %w", day, err)
		}
		from := contracts.Day(d.AddDate(0, 0, -todaySeriesDays).Format(time.DateOnly))
		var read error
		get := func(id string, since contracts.Day) compute.Series {
			if read != nil {
				return nil
			}
			var s compute.Series
			s, read = readSeries(ctx, rd.series, id, since, day)
			return s
		}
		getVol := func(id string) compute.Series {
			vr, ok := siteReaderOf[vol.Reader](rd, siteVolKey)
			if !ok || vr == nil {
				return get(id, from)
			}
			if read != nil {
				return nil
			}
			points, err := vr.VolPoints(ctx, id, from, day)
			read = err
			var s compute.Series
			for _, p := range points {
				s = append(s, compute.Point{Day: p.Day, Value: p.Value})
			}
			return s
		}
		cfg := marketStateConfig(a, rd)
		in := marketstateapi.Input{Day: day, Figures: cfg.Figures, Units: cfg.Units, Rules: cfg.Rules,
			Indicators: cfg.Indicators, Params: cfg.MarketParams,
			SP500: get("SP500", from), VIXCLS: getVol("VIXCLS"), VXVCLS: getVol("VXVCLS")}
		lq := liquidityapi.Input{Day: day, Params: cfg.LiquidityParams, BAMLH0A0HYM2: get("BAMLH0A0HYM2", todaySpreadFrom),
			SOFR: get("SOFR", from), IORB: get("IORB", from)}
		tenYear := get("DGS10", from)
		if read != nil {
			return out, read
		}
		out.Treasury, out.HighYield = todayMoveOf(tenYear), todayMoveOf(lq.BAMLH0A0HYM2)
		if cfg.Market != nil {
			ms := cfg.Market(in)
			out.Vix, out.SP500 = todayVix(ms), todayIndex(ms, in.SP500)
		}
		if cfg.Liquidity != nil {
			lr := cfg.Liquidity(lq)
			if r := lr.HighYieldRank; r.Reason == "" {
				if v, err := strconv.ParseFloat(r.Value, 64); err == nil {
					out.HighYieldRank, out.HighYieldSince = &v, r.First
				}
			}
			out.Overnight = todayOvernight(ctx, rd, lr, d)
		}
		return out, nil
	}
}

func todayMoveOf(s compute.Series) *today_page.Move {
	n := len(s)
	if n <= todayMove {
		return nil
	}
	return &today_page.Move{Level: s[n-1].Value, Change: s[n-1].Value - s[n-1-todayMove].Value, Day: s[n-1].Day}
}

// lastValue is the newest point of a history line.
func lastValue(l marketstateapi.Line) (float64, contracts.Day, bool) {
	if len(l.Points) == 0 {
		return 0, "", false
	}
	p := l.Points[len(l.Points)-1]
	v, err := strconv.ParseFloat(p.Value, 64)
	return v, p.Day, err == nil
}

func todayVix(ms marketstateapi.Result) *today_page.Vix {
	level, day, ok := lastValue(ms.History.VIX)
	ratio, ratioDay, okRatio := lastValue(ms.History.VIXTerm)
	if !ok || !okRatio || day != ratioDay {
		return nil
	}
	return &today_page.Vix{Level: level, Ratio: ratio, Day: day}
}

func todayIndex(ms marketstateapi.Result, sp compute.Series) *today_page.SP500 {
	below, err := strconv.ParseFloat(ms.Drawdown.Value, 64)
	if err != nil || ms.Drawdown.Reason != "" {
		return nil
	}
	out := &today_page.SP500{Below: below, HighDay: ms.Drawdown.Aux, Day: ms.Drawdown.Day}
	if n := len(sp); n > todayMove && sp[n-1-todayMove].Value != 0 {
		week := (sp[n-1].Value/sp[n-1-todayMove].Value - 1) * 100
		out.Week = &week
	}
	// the history holds a fraction
	if v, _, ok := lastValue(ms.History.Sp500Vs200d); ok {
		percent := v * 100
		out.VsMean200 = &percent
	}
	return out
}

// todayOvernight is SOFR against the reserve rate with the state of the liquidity page; a state that cannot be
// told is unavailable.
func todayOvernight(ctx context.Context, rd siteReaders, lr liquidityapi.Result, d time.Time) *today_page.Overnight {
	rate, errRate := strconv.ParseFloat(lr.SOFR.Value, 64)
	bp, errGap := strconv.ParseFloat(lr.SofrIorbBP.Value, 64)
	if errRate != nil || errGap != nil {
		return nil
	}
	out := &today_page.Overnight{Rate: rate, OverIORB: bp / 100, State: ls.Unavailable, Day: lr.SOFR.Day}
	if days, err := noSessions(ctx, rd.sessions, d); err == nil {
		if state, err := liquidityStateOf(ctx, rd.series, days, d); err == nil {
			out.State = state.State
		}
	}
	return out
}

// todayStockIDs is the stock id reader of the site, nil when it has none.
func todayStockIDs(rd siteReaders) market_state_page.StockIDReader {
	ids, _ := siteReaderOf[market_state_page.StockIDReader](rd, siteMarketStateIDsKey)
	return ids
}

// todayFunds are the closes of the market and of the sector funds, newest first.
type todayFunds struct {
	market blockapi.CloseIn
	funds  []blockapi.CloseIn
}

func readTodayFunds(ctx context.Context, ids market_state_page.StockIDReader, rd siteReaders, day contracts.Day) (todayFunds, error) {
	var out todayFunds
	d, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return out, fmt.Errorf("day %q: %w", day, err)
	}
	symbols := []string{todayMarket}
	for _, s := range marketStateSymbols() {
		if today_page.SectorName(s.Symbol) != "" {
			symbols = append(symbols, s.Symbol)
		}
	}
	rows, err := ids.StockIDs(ctx, symbols)
	if err != nil {
		return out, fmt.Errorf("read stock ids: %w", err)
	}
	byName := map[string]int64{}
	for _, r := range rows {
		byName[r.Name] = r.InstrumentID
	}
	from := contracts.Day(d.AddDate(0, 0, -todayBarDays).Format(time.DateOnly))
	for _, symbol := range symbols {
		in := blockapi.CloseIn{Symbol: symbol, Name: today_page.SectorName(symbol)}
		if id := byName[symbol]; id != 0 {
			bars, err := rd.bars.PriceBars(ctx, id, "trades", from, day)
			if err != nil {
				return out, fmt.Errorf("read bars of %s: %w", symbol, err)
			}
			for _, bar := range slices.Backward(bars) {
				in.Closes = append(in.Closes, bar.Close)
				in.Days = append(in.Days, contracts.Day(bar.SessionDay.Format(time.DateOnly)))
			}
		}
		if symbol == todayMarket {
			out.market = in
			continue
		}
		out.funds = append(out.funds, in)
	}
	return out, nil
}

// todaySectors are the 21-session gaps of the market state page.
func todaySectors(a *app, rd siteReaders, day contracts.Day,
	read func(context.Context) (todayFunds, error)) func(context.Context) (today_page.Sectors, error) {
	return func(ctx context.Context) (today_page.Sectors, error) {
		var out today_page.Sectors
		got, err := read(ctx)
		if err != nil {
			return out, err
		}
		cfg := marketStateConfig(a, rd)
		if cfg.Market == nil {
			return out, nil
		}
		ms := cfg.Market(marketstateapi.Input{Day: day, Figures: cfg.Figures, Units: cfg.Units, Rules: cfg.Rules,
			Indicators: cfg.Indicators, Params: cfg.MarketParams, Benchmark: got.market, Funds: got.funds})
		out.Day = ms.EndDay
		for _, f := range ms.Funds {
			if v, err := strconv.ParseFloat(f.Gap21.Value, 64); err == nil && f.Gap21.Reason == "" {
				out.Funds = append(out.Funds, today_page.Sector{Name: today_page.SectorName(f.Symbol), Gap: v})
			}
		}
		return out, nil
	}
}

func todayTrend(day contracts.Day, read func(context.Context) (todayFunds, error)) func(context.Context) (sectortrendapi.Result, error) {
	return func(ctx context.Context) (sectortrendapi.Result, error) {
		got, err := read(ctx)
		if err != nil {
			return sectortrendapi.Result{}, err
		}
		return sectortrend.Compute(sectortrendapi.Input{Day: day, Benchmark: got.market, Funds: got.funds}), nil
	}
}
