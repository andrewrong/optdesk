package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/shared"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidity"
	"github.com/andrewrong/optdesk/internal/compute/optionresult"
	"github.com/andrewrong/optdesk/internal/compute/pagefig"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/home_companies"
	"github.com/andrewrong/optdesk/internal/pages/home_household"
	"github.com/andrewrong/optdesk/internal/pages/home_macro"
	"github.com/andrewrong/optdesk/internal/pages/home_market"
	"github.com/andrewrong/optdesk/internal/pages/home_options"
	"github.com/andrewrong/optdesk/internal/pages/home_page"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// Design: docs/design/pages-real-data.md#17 ot-home-route.

// siteHomeRoute is the address of the page home_page under the site root; `/` redirects to it.
const siteHomeRoute = "home"

// homeName is the name of the page home_page, which pageNamed selects for ot page.
const homeName = "home_page"

func init() {
	registerPage(pageFamily{name: homeName, route: siteHomeRoute, order: 100, build: buildHome, named: homePageNamed})
}

// homeReadings is the reading function of the market and macro members: the winner readings of the view of
// the site (the demo view with the demo profile); with no view it answers no row, so each figure is a gap.
func homeReadings(a *app, rd siteReaders) compute.ReadingFunc {
	if a.profile.Name == "demo" && rd.view == nil {
		return demoSiteMarketReadings
	}
	if rd.view == nil {
		return func(context.Context, string, string, string, contracts.Day, contracts.Day) ([]contracts.ReadingRecord, error) {
			return nil, nil
		}
	}
	return rd.view.WinnerReadings
}

// noSeries is the series reader of a site with none: no point, so the market member shows a gap per index.
type noSeries struct{}

func (noSeries) SeriesPoints(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SeriesPoint, error) {
	return nil, nil
}

// homeResolver is the symbol resolver of the Companies rows: nil in the demo profile or without a catalog or names.
func homeResolver(a *app, rd siteReaders) *symbolIDs {
	if a.profile.Name == "demo" || rd.catalog == nil || rd.names == nil {
		return nil
	}
	stocks, _ := siteReaderOf[market_state_page.StockIDReader](rd, siteMarketStateIDsKey)
	return &symbolIDs{catalog: rd.catalog, names: rd.names, stocks: stocks}
}

// homeInstrumentID is the instrument of symbol, 0 with no resolver or no match.
func homeInstrumentID(ctx context.Context, ids *symbolIDs, symbol string) (int64, error) {
	if ids == nil {
		return 0, nil
	}
	id, ok, err := ids.ID(ctx, symbol)
	if err != nil || !ok {
		return 0, err
	}
	return id, nil
}

// homeRows are the Companies rows: every subject in the demo profile, else one per stored underlying with status
// active, paused or retired whose symbol is held, whatever its issuer (it may be empty), each with its instrument.
func homeRows(ctx context.Context, a *app, rd siteReaders, now time.Time) ([]home_companies.Row, error) {
	rows := []home_companies.Row{}
	ids := homeResolver(a, rd)
	add := func(s shared.Subject, bandOff, volOff bool) error {
		id, err := homeInstrumentID(ctx, ids, s.Symbol)
		if err != nil {
			return err
		}
		rows = append(rows, home_companies.Row{
			Issuer: s.Issuer, Market: s.Market, Symbol: s.Symbol, HandPrice: s.HandPrice, InstrumentID: id,
			BandOff: bandOff, VolatilityOff: volOff,
		})
		return nil
	}
	if a.profile.Name == "demo" {
		subjects, err := companiesSubjects(ctx, a, rd)
		if err != nil {
			return nil, err
		}
		for _, s := range subjects {
			if err := add(s, false, false); err != nil {
				return nil, err
			}
		}
		return rows, nil
	}
	if rd.underlying == nil {
		return rows, nil
	}
	stored, err := rd.underlying.Current(ctx)
	if err != nil {
		return nil, err
	}
	held, err := heldSymbols(ctx, rd, now)
	if err != nil {
		return nil, err
	}
	for _, r := range stored {
		switch r.Status {
		case underlying.StatusActive, underlying.StatusPaused, underlying.StatusRetired:
		default:
			continue
		}
		if !held[r.Symbol] {
			continue
		}
		// docs/design/underlyings.md Decision 6: fundamentals feed the band and options the volatility
		// figures, and only an active name is followed by either group.
		active := r.Status == underlying.StatusActive
		subject := shared.Subject{Issuer: r.Issuer, Market: r.Market, Symbol: r.Symbol, HandPrice: r.BuyPrice}
		if err := add(subject, !active || !r.Fundamentals || r.Issuer == "", !active || !r.Options); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// homeBuild builds the five members and composes the page for day.
func homeBuild(ctx context.Context, a *app, runID string, rd siteReaders, day contracts.Day, now time.Time) ([]byte, error) {
	if a.profile.Zone == nil {
		return nil, errors.New(homeName + ": no zone")
	}
	const scope = "home"
	build := buildIDOf(version)
	zone := a.profile.Zone
	read := homeReadings(a, rd)
	rows, err := homeRows(ctx, a, rd, now)
	if err != nil {
		return nil, err
	}
	hh, err := home_household.Build(ctx, home_household.Config{
		RunID: runID, BuildID: build, Scope: scope, Zone: zone, Alias: rd.aliasList()[0],
		Aliases: rd.aliasList(), Fx: rd.fx, Family: pagefig.NewFamily,
		Account: rd.noticeAccount, Sessions: rd.sessions, Figures: pagefig.New,
		Gaps: rd.gaps, GapDataset: householdGapDataset,
	}, day, now)
	if err != nil {
		return nil, err
	}
	cc := home_companies.Config{
		Zone: zone, Today: func() contracts.Day { return day }, RunID: runID, BuildID: build, Scope: scope, Rows: rows,
		Figures: pagefig.New,
	}
	if rd.bars != nil {
		cc.Bars = rd.bars
	}
	if rd.view != nil {
		cc.Read = rd.view
	}
	if rd.earnings != nil {
		cc.Earnings = rd.earnings
	}
	co, err := home_companies.Build(ctx, cc, now)
	if err != nil {
		return nil, err
	}
	series := rd.series
	if series == nil {
		series = noSeries{}
	}
	ma, err := home_macro.Build(ctx, home_macro.Config{
		RunID: runID, BuildID: build, Scope: scope, Zone: zone, Read: read,
		Series: series, Liquidity: liquidity.Compute, LiquidityParams: liquidity.TrialParams(),
		Events: rd.macroEvents,
	}, day, now)
	if err != nil {
		return nil, err
	}
	mc, err := homeMarketConfig(ctx, home_market.Config{RunID: runID, BuildID: build, Scope: scope, Zone: zone, Readings: read}, rd)
	if err != nil {
		return nil, err
	}
	mk, err := home_market.Build(ctx, mc, series, day, now)
	if err != nil {
		return nil, err
	}
	op, err := home_options.Build(ctx, home_options.Config{
		RunID: runID, BuildID: build, Scope: scope, Zone: zone,
		Ledger: rd.optionLedger, Replay: rd.ledgers, Fx: rd.fx, Income: optionresult.NewIncome,
		Structures: rd.structures, Tiles: pagefig.NewOptionTiles,
		StillHeld: stillHeld(a, rd.noticeAccount, rd.sessions, rd.optionLedger),
	}, day, now)
	if err != nil {
		return nil, err
	}
	hours := homeHours(ctx, rd)
	tm := homeTodayMembers(ctx, a, rd, day, now)
	return home_page.Compose(home_page.Input{
		RunID: runID, BuildID: build, Scope: scope, Zone: zone,
		Title: "Today", Say: "Five cards, one page.",
		CardLinks: home_page.CardLinks{
			Macro: "/macro", Market: "/" + siteMarketStateRoute, Household: "/" + siteHouseholdRoute,
			Companies: "/" + siteCompaniesRoute, Options: "/" + siteOptionRoute,
		},
		Household: hh, Companies: co, Macro: ma, Market: mk, Options: op, HoursNotices: hours,
		Notices: tm.notices, NoticesErr: tm.noticesErr, Structures: tm.structures, StructuresErr: tm.structuresErr,
	}, now)
}

// homeHours reads the hours notices; a failed read leaves the overview without notices, and so does no reader.
func homeHours(ctx context.Context, rd siteReaders) []hoursnotice.Notice {
	if rd.hours == nil {
		return nil
	}
	n, err := rd.hours.Notices(ctx)
	if err != nil {
		return nil
	}
	return n
}

type todayMembers struct {
	notices, structures       []byte
	noticesErr, structuresErr string
}

// homeTodayMembers builds the notices and structures pages for the today block. A deps without the page builders
// (a test app) leaves a member out without a gap.
func homeTodayMembers(ctx context.Context, a *app, rd siteReaders, day contracts.Day, now time.Time) todayMembers {
	clk := homeClock{now}
	var m todayMembers
	if a.deps.optionNoticesPage != nil {
		m.notices, m.noticesErr = homeMember(buildNotices(ctx, a, clk, string(day), rd))
	}
	if a.deps.structuresListPage != nil {
		m.structures, m.structuresErr = homeMember(buildPositions(ctx, a, clk, string(day), rd, kindList, "", url.Values{}))
	}
	return m
}

// homeClock is the clock of one home build: the build time.
type homeClock struct{ now time.Time }

func (c homeClock) Now() time.Time { return c.now }

// homeMember turns the result of a member builder into the Input fields of home_page: a failed member gives no
// document and a text for the error flag; the home page is built without it and shows a gap.
func homeMember(doc []byte, err error) ([]byte, string) {
	if err != nil {
		return nil, err.Error()
	}
	return doc, ""
}

// homeIndexIDs maps SPX, NDX and RUT to the instrument ids of their IBKR index bars. With no index id reader
// it answers no id and the market card keeps its FRED chart.
func homeIndexIDs(ctx context.Context, rd siteReaders) (map[string]int64, error) {
	idx, ok := siteReaderOf[market_state_page.IndexIDReader](rd, siteMarketStateIndexIDsKey)
	if !ok || idx == nil {
		return nil, nil
	}
	rows, err := idx.IndexIDs(ctx, []string{"SPX", "NDX", "RUT"})
	if err != nil {
		return nil, fmt.Errorf("read index ids: %w", err)
	}
	out := map[string]int64{}
	for _, r := range rows {
		if _, dup := out[r.Name]; dup {
			out[r.Name] = 0 // two instruments of one name: no unique id, the FRED chart stays
			continue
		}
		out[r.Name] = r.InstrumentID
	}
	return out, nil
}

// homeMarketConfig adds the IBKR index bars of obs.price_bar to the market card config when the site has them.
func homeMarketConfig(ctx context.Context, mc home_market.Config, rd siteReaders) (home_market.Config, error) {
	if vr, ok := siteReaderOf[vol.Reader](rd, siteVolKey); ok {
		mc.Vol = vr
	}
	if rd.bars == nil {
		return mc, nil
	}
	ids, err := homeIndexIDs(ctx, rd)
	if err != nil {
		return mc, err
	}
	mc.Bars, mc.IndexIDs = rd.bars, ids
	return mc, nil
}

// buildHome builds home_page per request for the day of dayFlag or today.
func buildHome(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	return homeBuild(ctx, a, "ot-serve", rd, day, clk.Now().UTC())
}

// homePageNamed returns home_page for ot page and a close function: the stores opened once as the site opens
// them (no reader with a missing line of .env, the gap pages of the members).
func homePageNamed(ctx context.Context, a *app) (pages.Page, func(), error) {
	if a.profile.Zone == nil {
		return pages.Page{}, nil, errors.New(homeName + " needs the owner's zone: " + zoneEnvName + " is not set")
	}
	rd := siteReaders{}
	closeFn := func() {}
	open := a.profile.Name == "demo"
	if !open {
		env, err := a.envFile()
		if err != nil {
			return pages.Page{}, nil, err
		}
		open = env[pagesDSNName] != ""
	}
	if open {
		var err error
		if rd, closeFn, err = openSiteReaders(ctx, a); err != nil {
			return pages.Page{}, nil, err
		}
	}
	build := func(ctx context.Context, ser store.SeriesReader, day contracts.Day, now time.Time) ([]byte, error) {
		r := rd
		if ser != nil {
			r.series = ser
		}
		return homeBuild(ctx, a, "ot-page", r, day, now)
	}
	return pages.Page{Meta: pages.Meta{Name: homeName, Schema: "page.home_page.v3"}, Build: build}, closeFn, nil
}
