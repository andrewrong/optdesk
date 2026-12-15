package main

import (
	"context"
	"errors"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/liquidityflow"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/macro_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/liquidity-view.md#7 liquidity-view-wire.

var errNoSessions = errors.New("session calendar unreadable: no session-day reader")

// macroViews is the ViewsFunc of the macro page: the split and the tightness state of the day, computed as
// `ot liquidity explain` does, from the series reader of the page and the session days of sessions (the pages line,
// view rd.session_day_r1). A nil sessions or a failed read makes the tightness row a gap; either error leaves the
// other row and the page alone.
func macroViews(sessions store.SessionDayReader) macro_page.ViewsFunc {
	return func(ctx context.Context, r store.SeriesReader, day contracts.Day) macro_page.LiquidityViews {
		var v macro_page.LiquidityViews
		d, err := time.Parse(schedDayLayout, string(day))
		if err != nil {
			v.FlowErr, v.StateErr = err, err
			return v
		}
		if in, err := liquidityFlowInput(ctx, r, d); err != nil {
			v.FlowErr = err
		} else {
			v.Flow = liquidityflow.Explain(in)
		}
		days, err := noSessions(ctx, sessions, d)
		if err == nil {
			v.State, err = liquidityStateOf(ctx, r, days, d)
		}
		v.StateErr = err
		return v
	}
}

func noSessions(ctx context.Context, sessions store.SessionDayReader, day time.Time) ([]contracts.Day, error) {
	if sessions == nil {
		return nil, errNoSessions
	}
	return readSessionDays(ctx, sessions, day)
}

// openMacroSessions opens the session-day reader of the macro page on the pages line; the reader is nil, with a
// no-op close, when there is no line or opener (the tightness row is then a gap).
func openMacroSessions(ctx context.Context, a *app) (store.SessionDayReader, func()) {
	if a.profile.Name == "demo" || a.deps.openSessionDay == nil {
		return nil, func() {}
	}
	env, err := a.envFile()
	if err != nil || env[store.DSNEnvPages] == "" {
		return nil, func() {}
	}
	sd, err := a.deps.openSessionDay(ctx, env[store.DSNEnvPages])
	if err != nil {
		return nil, func() {}
	}
	return sd, func() { _ = sd.Close() }
}
