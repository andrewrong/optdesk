package main

import (
	"context"
	"io"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/shared"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/companies_page"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/valuation.md#companies-route-band.

// siteCompaniesRoute is the address of the page companies_page under the site root.
const siteCompaniesRoute = "companies"

// companiesName is the name of the page companies_page, which pageNamed selects for ot page.
const companiesName = "companies_page"

func init() {
	registerPage(pageFamily{name: companiesName, route: siteCompaniesRoute, order: 50, build: buildCompanies, named: companiesPageNamed})
}

// siteFactsKey is the key of the fact reader that the site opener puts in siteReaders.ext.
const siteFactsKey = "companies_facts"

func init() { siteOpeners[siteFactsKey] = openCompaniesFacts }

// openCompaniesFacts opens the fact store on the pages line (role ot_ro_pages, reads the view only) and gives it as
// the reader of the page. Without the ext deps it gives no reader and goes on.
func openCompaniesFacts(ctx context.Context, a *app, track func(io.Closer, error) bool) (any, bool) {
	fd, ok := fundamentalsOf(a.deps)
	if !ok || fd.openFacts == nil {
		return nil, true
	}
	env, err := a.envFile()
	if err != nil {
		return nil, false
	}
	s, err := fd.openFacts(ctx, env[pagesDSNName])
	if !track(s, err) {
		return nil, false
	}
	return store.FactReader(s), true
}

// heldLookbackDays is how many days before the page day the positions are looked for when the day has none.
const heldLookbackDays = 6

// heldIssuers gives the Held function of the page: the issuers of the subjects whose symbol is held as stock in any
// alias of the site readers (heldSymbols), read for the newest of day and the days before it that has positions.
// A reader error is returned.
func heldIssuers(rd siteReaders, day contracts.Day, subjects []shared.Subject) func(context.Context) (map[string]bool, error) {
	return func(ctx context.Context) (map[string]bool, error) {
		t, err := time.Parse(dayLayout, string(day))
		if err != nil {
			return nil, err
		}
		symbols, err := heldSymbols(ctx, rd, t)
		if err != nil {
			return nil, err
		}
		held := map[string]bool{}
		for _, s := range subjects {
			if symbols[s.Symbol] {
				held[s.Issuer] = true
			}
		}
		return held, nil
	}
}

// buildCompaniesAt builds companies_page for day from the readers rd (a nil reader gives a gap). With the compute
// functions in the deps the inputs that entry 24 left nil are set by newCompaniesPage; without them only the
// price line is filled, with the hand price, and no row has a band.
func buildCompaniesAt(ctx context.Context, a *app, rd siteReaders, day contracts.Day, now time.Time) ([]byte, error) {
	subjects, err := companiesSubjects(ctx, a, rd)
	if err != nil {
		return nil, err
	}
	cfg := companies_page.Config{
		Zone: a.profile.Zone, Today: func() contracts.Day { return day }, Subjects: subjects,
	}
	if rd.view != nil {
		cfg.Read = rd.view
	}
	if rd.account != nil && a.profile.Name != "demo" {
		cfg.Held = heldIssuers(rd, day, subjects)
	}
	if fd, ok := fundamentalsOf(a.deps); ok {
		facts, _ := siteReaderOf[store.FactReader](rd, siteFactsKey)
		stocks, _ := siteReaderOf[market_state_page.StockIDReader](rd, siteMarketStateIDsKey)
		in := companiesInputs{
			Facts: facts, Series: rd.series, Catalog: rd.catalog, Names: rd.names, Eod: rd.eod, Terms: rd.terms,
			Bars: rd.bars, Stocks: stocks, Price: sitePrice(a, rd, func() time.Time { return now }),
		}
		cfg = withCompaniesPepb(newCompaniesPage(cfg, in, fd.fn), in)
	}
	return companies_page.Build(ctx, cfg, now)
}

// buildCompanies builds companies_page per request for the day of dayFlag or today, from the view reader of the site.
func buildCompanies(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	return buildCompaniesAt(ctx, a, rd, day, clk.Now().UTC())
}

// companiesPageNamed returns companies_page for ot page and a close function: the site readers opened once with the
// pages line of .env, no reader with a missing line, or the demo view with the demo profile. The series reader that
// ot page opens, when given, replaces the one of the site readers.
func companiesPageNamed(ctx context.Context, a *app) (pages.Page, func(), error) {
	var rd siteReaders
	closeFn := func() {}
	switch a.profile.Name {
	case "demo":
		rd = siteReaders{view: demoView{}}
	default:
		env, err := a.envFile()
		if err != nil {
			return pages.Page{}, nil, err
		}
		if env[pagesDSNName] != "" {
			r, closeAll, err := openSiteReaders(ctx, a)
			if err != nil {
				return pages.Page{}, nil, err
			}
			rd, closeFn = r, closeAll
		}
	}
	build := func(ctx context.Context, ser store.SeriesReader, day contracts.Day, now time.Time) ([]byte, error) {
		r := rd
		if ser != nil {
			r.series = ser
		}
		return buildCompaniesAt(ctx, a, r, day, now)
	}
	return pages.Page{Meta: pages.Meta{Name: companiesName}, Build: build}, closeFn, nil
}
