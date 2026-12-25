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
	"github.com/andrewrong/optdesk/internal/store/candidaterange"
)

// companyCandidates are the reads of the candidate rows of one company. runs says whether a day has a run and
// gives the yen rows, which the candidates page also reads from the old rows; ranged gives the US rows, of the
// results or of the old rows, and no other currency.
type companyCandidates struct {
	ranged candidaterange.Reader
	runs   companyCandidateReader
}

// companyCandidatesOf picks the company reads of the candidate store of the site; ok is false without both.
func companyCandidatesOf(cands store.CandidateReader) (companyCandidates, bool) {
	s, ok := cands.(interface {
		CandidateRange() candidaterange.Reader
		CompanyRuns() companyCandidateReader
	})
	if !ok {
		return companyCandidates{}, false
	}
	out := companyCandidates{ranged: s.CandidateRange(), runs: s.CompanyRuns()}
	return out, out.ranged != nil && out.runs != nil
}

// shortPuts are the short puts of the underlyings in the newest run of the day and currency; ran is false without
// a run.
func (c companyCandidates) shortPuts(ctx context.Context, day contracts.Day, currency string,
	underlyings []int) ([]store.Candidate, bool, error) {
	old, ran, err := c.runs.CompanyCandidates(ctx, day, "short_put", currency, underlyings)
	if err != nil || !ran || currency != instrumentclass.CurrencyUSD {
		return old, ran, err
	}
	rows, err := c.ranged.CandidatesRange(ctx, day, day, []string{"short_put"}, underlyings)
	return rows, err == nil, err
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
	cands, ok := companyCandidatesOf(rd.cands)
	ids, _ := siteReaderOf[market_state_page.StockIDReader](rd, siteMarketStateIDsKey)
	if a.profile.Zone == nil || a.profile.Name == "demo" {
		return
	}
	if !ok || ids == nil {
		a.log.Warn("company puts not wired", "component", "ot", "candidates", ok, "stock_ids", ids != nil)
		return
	}
	in.Puts = companyPutsOf(a, rd, cands, ids, clk)
}

// companyPutsFunc is company_page.Input.Puts.
type companyPutsFunc = func(context.Context, []string, string, contracts.Day) (company_page.PutsRead, error)

// companyPutsOf judges the company's own candidate rows with the Config of the candidates page.
func companyPutsOf(a *app, rd siteReaders, cands companyCandidates, ids market_state_page.StockIDReader,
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
				return cands.shortPuts(ctx, d, stored, underlyings)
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
