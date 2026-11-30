package main

import (
	"context"
	"errors"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/pages"
)

// siteMarketRoute is the address of the page market_page under the site root. It is not an item of the
// bar of the site: it is reached by its address (docs/design/market-page-producer.md, Decision 8).
const siteMarketRoute = "market"

// buildMarket builds market_page per request for the day of dayFlag or today, from the winner readings of
// the reader of the site (rd.view, opened once per process) and from its series reader; the demo profile
// reads fixed demo readings instead and opens nothing. A nil zone is an error.
func buildMarket(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	if a.profile.Zone == nil {
		return nil, errors.New("market_page: no zone")
	}
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	readings := noSiteReadings // nil view: every figure is a gap
	if rd.view != nil {
		readings = rd.view.WinnerReadings
	}
	if a.profile.Name == "demo" {
		readings = demoSiteMarketReadings
	}
	series := rd.series
	if series == nil { // no series reader: every series is a gap
		series = noSiteSeries{}
	}
	return newSiteMarketPage(a, readings).Build(ctx, series, day, clk.Now().UTC())
}

// newSiteMarketPage calls deps.marketPage with the plain arguments (run id "ot-serve", scope "market").
func newSiteMarketPage(a *app, readings compute.ReadingFunc) pages.Page {
	return a.deps.marketPage(a.profile.Zone, "ot-serve", buildIDOf(version), "market", readings)
}
