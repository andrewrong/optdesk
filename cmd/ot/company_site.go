package main

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/cashvalue"
	"github.com/andrewrong/optdesk/internal/compute/companydata"
	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
	"github.com/andrewrong/optdesk/internal/compute/gonumstats"
	"github.com/andrewrong/optdesk/internal/compute/pepb"
	"github.com/andrewrong/optdesk/internal/compute/valuelines"
	"github.com/andrewrong/optdesk/internal/compute/valuelinesapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/company_page"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/pages/valuation_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

// siteCompanyRoute is the address of the page company_page under the site root.
const siteCompanyRoute = "company"

// companyPageName is the name of the page for ot page.
const companyPageName = "company_page"

func init() {
	registerPage(pageFamily{name: companyPageName, route: siteCompanyRoute, order: 195, build: buildCompanyPage, named: companyPageNamed})
}

// buildCompanyPage builds company_page per request; the company is the query parameter c. No option reader is
// passed: the page reads no option chain.
func buildCompanyPage(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	in := companyPageInput(rd, day, clk.Now().UTC())
	withCompanyOwn(a, clk, rd, &in)
	in.Key = queryOf(ctx).Get(companyQuartersQuery)
	return company_page.Build(ctx, in)
}

// companyPageInput wires the readers of the site and the calculators of the other pages; a reader the site has
// not opened stays nil, the page then shows its reason.
func companyPageInput(rd siteReaders, day contracts.Day, now time.Time) company_page.Input {
	// Typed as the port: valuation_page.Resolve must not receive the implementation type (go-arch-lint deep scan).
	var calc valuelinesapi.Calculator = valuelines.New()
	closes := valuationClosesOf(rd)
	in := company_page.Input{
		Now: now, Today: day, Underlyings: rd.underlying, Valuation: valuationReaderOf(rd),
		Facts: companyFacts(rd), Filings: valuationFilingsOf(rd), Earnings: rd.earnings, Series: rd.series,
		Quarters: companydata.Calc{}, Lines: calc, Stale: valuation_page.Stale,
		Health: companyhealth.Compute, Cash: cashvalue.Compute, CashParams: cashvalue.DefaultParams(),
		PE: pepb.New(gonumstats.New()),
		Resolve: func(ctx context.Context, e valuation.Entry, st valuation.State, day contracts.Day) (*company_page.Resolved, error) {
			r, err := valuation_page.Resolve(ctx, e, st, closes, calc, day)
			if err != nil || r == nil {
				return nil, err
			}
			return &company_page.Resolved{Lines: r.Lines, Band: r.Band, Close: r.Close, CloseDay: r.CloseDay}, nil
		},
	}
	if in.Underlyings == nil {
		in.Underlyings = noSiteRows{}
	}
	if ids, _ := siteReaderOf[market_state_page.StockIDReader](rd, siteMarketStateIDsKey); ids != nil && rd.bars != nil {
		in.Bars = companyPageBarsOf(ids, rd)
	}
	return in
}

// companyPageBarsFunc is company_page.Input.Bars.
type companyPageBarsFunc = func(context.Context, string, contracts.Day, contracts.Day) ([]contracts.PriceBar, error)

// companyPageBarsOf reads the traded bars of one symbol; a symbol with no instrument has none.
func companyPageBarsOf(ids market_state_page.StockIDReader, rd siteReaders) companyPageBarsFunc {
	return func(ctx context.Context, symbol string, from, to contracts.Day) ([]contracts.PriceBar, error) {
		names, err := ids.StockIDs(ctx, []string{symbol})
		if err != nil || len(names) == 0 {
			return nil, err
		}
		return rd.bars.PriceBars(ctx, names[0].InstrumentID, "trades", from, to)
	}
}

// companyPageNamed gives the page to ot page: no company is chosen, so it lists the companies.
func companyPageNamed(ctx context.Context, a *app) (pages.Page, func(), error) {
	rd, closeFn, err := companyNamedReaders(ctx, a)
	if err != nil {
		return pages.Page{}, nil, err
	}
	build := func(ctx context.Context, _ store.SeriesReader, day contracts.Day, now time.Time) ([]byte, error) {
		return company_page.Build(ctx, companyPageInput(rd, day, now.UTC()))
	}
	return pages.Page{Meta: pages.Meta{Name: companyPageName, Schema: "page.company_page.v1"}, Build: build}, closeFn, nil
}
