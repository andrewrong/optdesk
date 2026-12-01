package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/store"
)

// marketName is the name of the page market_page, which ot page tests before pageNamed.
const marketName = "market_page"

// marketPage returns the page market_page built over the stored readings, and a close function
// the caller defers: the winner readings of the view opened once with the pages line of .env
// (readingViewReader), or the demo readings with the demo profile (no store). The series
// store is the argument of Build, which ot page opens with seriesReader. A nil zone is an error
// raised before any store is opened.
func marketPage(ctx context.Context, a *app) (pages.Page, func(), error) {
	if a.profile.Zone == nil {
		return pages.Page{}, nil, errors.New("market_page needs the owner's zone: " + zoneEnvName + " is not set")
	}
	if a.profile.Name == "demo" {
		return newMarketPage(a, demoMarketReadings), func() {}, nil
	}
	v, closeView, err := readingViewReader(ctx, a)
	if err != nil {
		return pages.Page{}, nil, err
	}
	return newMarketPage(a, v.WinnerReadings), closeView, nil
}

// newMarketPage calls deps.marketPage with the plain arguments, as newMacroPage fills its own.
func newMarketPage(a *app, readings compute.ReadingFunc) pages.Page {
	return a.deps.marketPage(a.profile.Zone, "ot-page", buildIDOf(version), "market", readings)
}

// readingViewReader returns the reading-view reader of ot page and a close function: the demo
// reader with the demo profile (no store), else the view reader opened with the .env line
// pages line, which is the role ot_ro_pages.
func readingViewReader(ctx context.Context, a *app) (store.ReadingViewReader, func(), error) {
	if a.profile.Name == "demo" {
		return demoView{}, func() {}, nil
	}
	env, err := a.envFile()
	if err != nil {
		return nil, nil, err
	}
	line := store.DSNEnvPages
	dsn := env[line]
	if dsn == "" {
		return nil, nil, fmt.Errorf("%s is missing in .env", line)
	}
	v, err := a.deps.openReadingView(ctx, dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("open reading view with %s failed", line)
	}
	return v, func() { _ = v.Close() }, nil
}
