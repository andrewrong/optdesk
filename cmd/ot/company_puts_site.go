package main

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/company_page"
	"github.com/andrewrong/optdesk/internal/pages/household_page"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/pages/option_candidates_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// companyCandidateReader reads the candidate rows of some underlyings only (candidate.Store).
type companyCandidateReader interface {
	CompanyCandidates(ctx context.Context, day contracts.Day, kind, currency string,
		underlyings []int) ([]store.Candidate, bool, error)
}

// withCompanyOwn gives the company page the family's holding of the company and the puts to sell. A site that
// cannot open a reader leaves it nil, the block then shows its reason.
func withCompanyOwn(a *app, clk clock.Clock, rd siteReaders, in *company_page.Input) {
	if a.profile.Zone != nil {
		cfg := householdConfig(a, rd)
		in.Holdings = func(ctx context.Context, symbols []string, day contracts.Day) (company_page.Holding, error) {
			e, err := household_page.CompanyExposure(ctx, cfg, symbols, day)
			return company_page.Holding(e), err
		}
	}
	cands, ok := rd.cands.(companyCandidateReader)
	ids, _ := siteReaderOf[market_state_page.StockIDReader](rd, siteMarketStateIDsKey)
	if a.profile.Zone == nil || a.profile.Name == "demo" || !ok || ids == nil {
		return
	}
	in.Puts = companyPutsOf(a, rd, cands, ids, clk)
}

// companyPutsFunc is company_page.Input.Puts.
type companyPutsFunc = func(context.Context, []string, string, contracts.Day) (company_page.PutsRead, error)

// companyPutsOf judges the company's own candidate rows with the Config of the candidates page.
func companyPutsOf(a *app, rd siteReaders, cands companyCandidateReader, ids market_state_page.StockIDReader,
	clk clock.Clock) companyPutsFunc {
	return func(ctx context.Context, symbols []string, currency string, day contracts.Day) (company_page.PutsRead, error) {
		names, err := ids.StockIDs(ctx, symbols)
		if err != nil || len(names) == 0 {
			return company_page.PutsRead{}, err
		}
		underlyings := make([]int, len(names))
		for i, n := range names {
			underlyings[i] = int(n.InstrumentID)
		}
		// The US group of the candidates page has the empty currency.
		stored, group := instrumentclass.CurrencyUSD, ""
		if currency == instrumentclass.CurrencyJPY {
			stored, group = currency, currency
		}
		at := clk.Now().UTC()
		gd, rows, err := option_candidates_page.CompanyRows(ctx, day, group, at,
			func(ctx context.Context, d contracts.Day) ([]store.Candidate, bool, error) {
				return cands.CompanyCandidates(ctx, d, "short_put", stored, underlyings)
			})
		if err != nil {
			return company_page.PutsRead{}, err
		}
		readers := candidateReaders{Names: rd.names, FX: rd.fx, Price: sitePrice(a, rd, clk.Now)}
		withTierReaders(a, rd, &readers)
		readers.Calendar = siteCandidateCalendar(a, rd)
		readers.OpenRows = rd.open
		cfg := candidatesConfig(a.profile.Zone, "ot-serve", buildIDOf(version), "candidates", readers)
		r, err := option_candidates_page.CompanyPuts(ctx, cfg, rows, gd, group, at)
		if err != nil {
			return company_page.PutsRead{}, fmt.Errorf("company puts: %w", err)
		}
		return company_page.PutsRead(r), nil
	}
}
