package main

import (
	"context"
	"errors"
	"strings"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/option_boards"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
)

// Design: docs/design/option-page-builders.md#6-stock-option-page-route.

// siteStockRoute is the prefix of the one-stock option page: options/stock and options/stock/<key>.
const siteStockRoute = "options/stock"

func init() {
	// No name and no named: the page needs a key, so ot page --name does not know it.
	registerPage(pageFamily{route: siteStockRoute, buildKey: stockBuild})
}

// stockBuild builds stock_option_page per request for the company key (the issuer of a stored row; "" takes the
// first ok row of the data day) and the day of dayFlag or today, from the candidate, option_eod and name readers
// of the site and the reading reader of the site (rd.view, for vol_view), with the overlay reader of the open and
// refresh rows (rd.openQuotes) and the state of the refresh button of its stock; a nil reader gives the page its
// own gap. A nil zone is an error.
func stockBuild(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders, key string) ([]byte, error) {
	if a.profile.Zone == nil {
		return nil, errors.New("stock_option_page: no zone")
	}
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	cands, syms, market := rd.cands, stockSymbols(ctx, rd.cands, rd, day, key), "US"
	if jp, jpDay, ok := tokyoStock(ctx, clk, dayFlag, rd, key); len(syms) == 0 && ok {
		cands, day, market = jp, jpDay, "JP"
		syms = stockSymbols(ctx, jp, rd, day, key)
	}
	cfg := stockConfig(a, rd, key, sitePrice(a, rd, clk.Now))
	// The tiers are of the stored rows, as on the candidates page, not of the live overlay.
	currency := ""
	if market == "JP" {
		currency = instrumentclass.CurrencyJPY
	}
	cfg.Tiers = stockTiers(a, rd, cands, currency, clk.Now().UTC())
	cfg.Candidates = rd.live.candidates(cands)
	cfg.Currency = currency
	cfg.Refresh = rd.live.stateIn(ctx, syms, market)
	cfg.LiveSpot = rd.live.liveSpot
	return option_boards.NewStockPage(cfg).Build(ctx, nil, day, clk.Now().UTC())
}

// stockConfig is the config of stock_option_page from the readers of the site and the one current price reader.
func stockConfig(a *app, rd siteReaders, key string, price *shared.PriceReader) option_boards.StockConfig {
	return option_boards.StockConfig{
		RunID: "ot-serve", BuildID: buildIDOf(version), Scope: "stock", Zone: a.profile.Zone,
		Candidates: rd.cands, Eod: rd.eod, Names: rd.names, Readings: rd.view, Key: key,
		Quotes: rd.openQuotes(), CurrentPrice: currentPriceFunc(price), FX: rd.fx,
	}
}

// stockSymbols is the ticker of the company the page shows: the underlying of the first ok short put whose ticker
// or issuer is key ("" takes the first ok row). At most one symbol.
func stockSymbols(ctx context.Context, cands store.CandidateReader, rd siteReaders, day contracts.Day, key string) []string {
	upper := strings.ToUpper(key)
	out := cardSymbols(ctx, cands, rd.names, day, func(c store.Candidate, ticker string) bool {
		return key == "" || ticker == upper || c.Issuer == key
	})
	if len(out) > 1 {
		out = out[:1]
	}
	return out
}

// jpCandidates reads the yen rows of a candidatecur.Reader as the candidate reader of a stock page.
type jpCandidates struct{ r candidatecur.Reader }

// Candidates returns the JPY rows of kind written on day.
func (j jpCandidates) Candidates(ctx context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	rows, err := j.r.CandidatesIn(ctx, day, kind, instrumentclass.CurrencyJPY)
	if err != nil {
		return nil, err
	}
	out := make([]store.Candidate, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Candidate)
	}
	return out, nil
}

// tokyoStock reports whether key is a Tokyo stock with an ok yen short put on the Tokyo day (dayFlag when set), and
// returns the yen candidate reader and that day. A site without the yen reader is never a Tokyo stock.
func tokyoStock(ctx context.Context, clk clock.Clock, dayFlag string, rd siteReaders, key string) (store.CandidateReader, contracts.Day, bool) {
	if rd.candCur == nil || key == "" {
		return nil, "", false
	}
	markets, err := liveMarkets()
	if err != nil {
		return nil, "", false
	}
	day := markets[1].dayOf(clk.Now())
	if dayFlag != "" {
		day = contracts.Day(dayFlag)
	}
	jp := jpCandidates{rd.candCur}
	if len(stockSymbols(ctx, jp, rd, day, key)) == 0 {
		return nil, "", false
	}
	return jp, day, true
}
