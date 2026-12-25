package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/today_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: R-optdesk-419.

// siteTodayRoute is the address of the page today_page under the site root; `/` still goes to home.
const siteTodayRoute = "today"

// todayName is the name of the page for ot page.
const todayName = "today_page"

func init() {
	registerPage(pageFamily{name: todayName, route: siteTodayRoute, order: 210, build: buildToday, named: todayPageNamed})
}

// buildToday builds today_page per request. A request that keeps the reads of its build gets recording readers.
func buildToday(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	if a.profile.Zone == nil {
		return nil, errors.New(todayName + ": no zone")
	}
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	if log := readLogOf(ctx); log != nil {
		rd = log.watchSite(rd)
	}
	return today_page.Build(ctx, todayInput(a, rd, day, clk.Now()))
}

// todayInput wires the providers of the blocks; a block whose reader the site has not opened has none.
func todayInput(a *app, rd siteReaders, day contracts.Day, now time.Time) today_page.Input {
	in := today_page.Input{Now: now.In(a.profile.Zone), Today: day}
	if rd.series != nil {
		in.Macro = todayMacro(a, rd, day)
	}
	if rd.sessions != nil {
		in.Sessions = todaySessions(rd, day)
	}
	if ids := todayStockIDs(rd); ids != nil && rd.bars != nil {
		funds := once(func(ctx context.Context) (todayFunds, error) { return readTodayFunds(ctx, ids, rd, day) })
		in.Sectors = todaySectors(a, rd, day, funds)
		in.Trend = todayTrend(day, funds)
	}
	var firms func(context.Context) (todayFirms, error)
	if rd.underlying != nil {
		firms = once(func(ctx context.Context) (todayFirms, error) { return readTodayFirms(ctx, rd, day, now) })
		in.Companies = func(ctx context.Context) ([]today_page.Company, error) {
			got, err := firms(ctx)
			return got.companies, err
		}
	}
	if rd.noticeAccount != nil {
		in.Account = todayAccountOf(a, rd, day, now.UTC())
	}
	if rd.macroEvents != nil {
		in.Coming = todayComing(a, rd, day, firms)
	}
	return in
}

// todaySessions are the calendar days of the US market from day on, far enough to hold the next open one.
func todaySessions(rd siteReaders, day contracts.Day) func(context.Context) ([]contracts.SessionDay, error) {
	return func(ctx context.Context) ([]contracts.SessionDay, error) {
		from, err := time.Parse(time.DateOnly, string(day))
		if err != nil {
			return nil, fmt.Errorf("day %q: %w", day, err)
		}
		to := contracts.Day(from.AddDate(0, 0, 14).Format(time.DateOnly))
		return rd.sessions.SessionDays(ctx, instrumentclass.CalendarUS, day, to)
	}
}

// once reads at the first call only and gives the same answer to the later ones of one build.
func once[T any](read func(context.Context) (T, error)) func(context.Context) (T, error) {
	var done bool
	var v T
	var err error
	return func(ctx context.Context) (T, error) {
		if !done {
			v, err = read(ctx)
			done = true
		}
		return v, err
	}
}

// todayPageNamed returns today_page for ot page and a close function: the stores opened once as the site opens them.
func todayPageNamed(ctx context.Context, a *app) (pages.Page, func(), error) {
	if a.profile.Zone == nil {
		return pages.Page{}, nil, errors.New(todayName + " needs the owner's zone: " + zoneEnvName + " is not set")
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
	build := func(ctx context.Context, _ store.SeriesReader, day contracts.Day, now time.Time) ([]byte, error) {
		return today_page.Build(ctx, todayInput(a, rd, day, now))
	}
	return pages.Page{Meta: pages.Meta{Name: todayName, Schema: "page.today_page.v1"}, Build: build}, closeFn, nil
}

// decodePage reads the fields of a built page that v names.
func decodePage(doc []byte, v any) error {
	if err := json.Unmarshal(doc, v); err != nil {
		return fmt.Errorf("%s: read a built page: %w", todayName, err)
	}
	return nil
}

// versionedPages are the routes that answer 304 without building while the data they read is unchanged.
func versionedPages(a *app, clk clock.Clock, dayFlag string, rd siteReaders) map[string]*candidateVersioner {
	return map[string]*candidateVersioner{
		siteCandidatesRoute: newCandidateVersioner(a, clk, dayFlag, rd),
		siteTodayRoute:      newTodayVersioner(a, clk, dayFlag, rd),
	}
}
