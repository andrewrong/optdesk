package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/liquidityflow"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/liquidity_page"
	"github.com/andrewrong/optdesk/internal/pages/macro_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
)

// siteLiquidityRoute is the address of the page liquidity_page under the site root.
const siteLiquidityRoute = "liquidity"

// liquidityEventDays is how many days after the page day the calendar reads stored macro events.
const liquidityEventDays = 28

func init() {
	registerPage(pageFamily{route: siteLiquidityRoute, build: buildLiquidity})
}

// buildLiquidity builds liquidity_page for the day of dayFlag or today from the series reader of the site, which
// the page reads back to 2000.
func buildLiquidity(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	if rd.series == nil {
		return nil, errSiteNoReader
	}
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	return liquidityPageJSON(ctx, rd.series, rd.sessions, rd.macroEvents, day, clk.Now().UTC(), "ot-serve")
}

// liquidityPageJSON gathers the inputs of liquidity_page and builds it. A failed tightness evaluation (no session
// reader, unreadable series) leaves the state empty, which the page shows as unavailable; stored events are optional.
func liquidityPageJSON(ctx context.Context, r store.SeriesReader, sessions store.SessionDayReader, events macroevent.Reader,
	day contracts.Day, now time.Time, runID string) ([]byte, error) {
	d, err := time.Parse(schedDayLayout, string(day))
	if err != nil {
		return nil, fmt.Errorf("liquidity page day %q: %w", day, err)
	}
	var state ls.Result
	if days, err := noSessions(ctx, sessions, d); err == nil {
		state, _ = liquidityStateOf(ctx, r, days, d)
	}
	cal, err := liquidityCalendar(ctx, events, d)
	if err != nil {
		return nil, err
	}
	return liquidity_page.Build(ctx, liquidity_page.Input{RunID: runID, Now: now, Day: day, Reader: r,
		Flow: liquidityflow.Explain, State: state, Events: cal})
}

// liquidityCalendar lists the stored macro events of the four weeks after d; no reader gives none.
func liquidityCalendar(ctx context.Context, events macroevent.Reader, d time.Time) ([]liquidity_page.CalendarEvent, error) {
	if events == nil {
		return nil, nil
	}
	from := contracts.Day(d.AddDate(0, 0, 1).Format(schedDayLayout))
	to := contracts.Day(d.AddDate(0, 0, liquidityEventDays).Format(schedDayLayout))
	rows, err := events.Between(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("liquidity page events: %w", err)
	}
	out := make([]liquidity_page.CalendarEvent, 0, len(rows))
	for _, e := range rows {
		out = append(out, liquidity_page.CalendarEvent{Day: e.Date, Text: e.Kind})
	}
	return out, nil
}

// liquidityCard is the CardFunc of the macro page: the state word and the headline of the liquidity page of the
// same day, taken from the page the route serves; its built_at is unused, so the time is zero.
func liquidityCard(events macroevent.Reader, sessions store.SessionDayReader) macro_page.CardFunc {
	return func(ctx context.Context, r store.SeriesReader, day contracts.Day) (macro_page.LiquidityCard, error) {
		b, err := liquidityPageJSON(ctx, r, sessions, events, day, time.Time{}, "ot-serve")
		if err != nil {
			return macro_page.LiquidityCard{}, err
		}
		var p struct {
			Hero struct {
				State    string `json:"state"`
				Headline string `json:"headline"`
			} `json:"hero"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return macro_page.LiquidityCard{}, err
		}
		if p.Hero.State == "" || p.Hero.Headline == "" {
			return macro_page.LiquidityCard{}, errors.New("liquidity page has no hero")
		}
		return macro_page.LiquidityCard{StateWord: p.Hero.State, Headline: p.Hero.Headline}, nil
	}
}
