package main

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/fundingcal"
	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	"github.com/andrewrong/optdesk/internal/compute/liquiditystate"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	stateLookbackDays = 260 // calendar days of series and sessions before the day
	stateLookaheadDay = 80  // calendar days of sessions after it: the funding calendar looks to the end of next month
	// sessionPadDays: the funding calendar of the oldest series day looks at the previous month, whose anchors roll
	// back over non-business days; sessions must reach that far before the series start, or Labels fails with
	// "no business day within ..." and the tightness row is a gap (R-244).
	sessionPadDays = 45
)

// liquidityStateText is the tightness state of day as text. A source that cannot be read makes
// a one-line reason, never a failed command: the split above it stays.
func (a *app) liquidityStateText(ctx context.Context, env map[string]string, ser seriesRead, day time.Time) string {
	res, err := a.liquidityState(ctx, env, ser, day)
	if err != nil {
		return fmt.Sprintf("liquidity state: unavailable (%v)\n", err)
	}
	return liquiditystate.Report(res)
}

func (a *app) liquidityState(ctx context.Context, env map[string]string, ser seriesRead, day time.Time) (ls.Result, error) {
	sessions, err := a.sessionDays(ctx, env[store.DSNEnvRunner], day)
	if err != nil {
		return ls.Result{}, err
	}
	return liquidityStateOf(ctx, ser, sessions, day)
}

// liquidityStateOf evaluates the tightness state of day from the series of ser and the XNYS session days.
func liquidityStateOf(ctx context.Context, ser seriesRead, sessions []contracts.Day, day time.Time) (ls.Result, error) {
	var err error
	in := ls.Input{Day: contracts.Day(day.Format(schedDayLayout)), Series: map[string]compute.Series{}}
	in.BusinessDays = sessions
	isBD := func(d contracts.Day) bool { return slices.Contains(sessions, d) }
	rules, err := fundingcal.Default()
	if err != nil {
		return ls.Result{}, err
	}
	in.Labels = func(d contracts.Day) ([]fundingcalapi.Label, error) { return fundingcal.Labels(rules, d, isBD) }
	from := contracts.Day(day.AddDate(0, 0, -stateLookbackDays).Format(schedDayLayout))
	for _, id := range ls.Required {
		if in.Series[id], err = readSeries(ctx, ser, id, from, in.Day); err != nil {
			return ls.Result{}, err
		}
	}
	return liquiditystate.Evaluate(in)
}

// sessionDays reads the XNYS session days around day from the runner line.
func (a *app) sessionDays(ctx context.Context, dsn string, day time.Time) ([]contracts.Day, error) {
	if dsn == "" || a.deps.openSessionDay == nil {
		return nil, fmt.Errorf("session calendar unreadable: %s is not set", store.DSNEnvRunner)
	}
	sd, err := a.deps.openSessionDay(ctx, dsn)
	if err != nil {
		return nil, causefDSN(err, dsn, "open session-day store with %s failed", store.DSNEnvRunner)
	}
	defer func() { _ = sd.Close() }()
	return readSessionDays(ctx, sd, day)
}

// readSessionDays reads the XNYS session days around day from r (rd.session_day_r1).
func readSessionDays(ctx context.Context, r store.SessionDayReader, day time.Time) ([]contracts.Day, error) {
	from := contracts.Day(day.AddDate(0, 0, -stateLookbackDays-sessionPadDays).Format(schedDayLayout))
	to := contracts.Day(day.AddDate(0, 0, stateLookaheadDay).Format(schedDayLayout))
	rows, err := r.SessionDays(ctx, ledgerCalendar, from, to)
	if err != nil {
		return nil, fmt.Errorf("read session days failed: %w", err)
	}
	var out []contracts.Day
	for _, r := range rows {
		if r.IsSession {
			out = append(out, contracts.Day(r.SessionDay.Format(schedDayLayout)))
		}
	}
	return out, nil
}

// readSeries reads id between from and to as a series ascending by day: the latest vintage of
// each observation day, points without a value dropped.
func readSeries(ctx context.Context, r seriesRead, id string, from, to contracts.Day) (compute.Series, error) {
	pts, err := r.SeriesPoints(ctx, id, from, to)
	if err != nil {
		return nil, fmt.Errorf("read %s failed: %w", id, err)
	}
	best := map[contracts.Day]contracts.SeriesPoint{}
	for _, p := range pts {
		if p.Value == nil || math.IsNaN(*p.Value) {
			continue
		}
		d := contracts.Day(p.ObservationDate.Format(schedDayLayout))
		if old, ok := best[d]; !ok || p.PublishedAt.After(old.PublishedAt) {
			best[d] = p
		}
	}
	out := make(compute.Series, 0, len(best))
	for d, p := range best {
		out = append(out, compute.Point{Day: d, Value: *p.Value})
	}
	slices.SortFunc(out, func(x, y compute.Point) int { return cmp.Compare(x.Day, y.Day) })
	return out, nil
}
