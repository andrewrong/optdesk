package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/closedlegs"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	// captureLookbackDays are the calendar days of session days read to find the newest capture, and
	// captureProbe the session days asked for one, as the structures pages do.
	captureLookbackDays = 14
	captureProbe        = 4
)

// stillHeld is the HeldFilter of the pages: closedlegs on the newest capture of the alias and the last day its
// statement covers. A reader that is missing gives nil (every ledger leg is held), and so does the demo
// profile. A read that fails holds every leg too: a position is never hidden for want of data.
func stillHeld(a *app, account store.AccountReader, sessions store.SessionDayReader,
	ledger store.OptionLedgerReader) shared.HeldFilter {
	if a.profile.Name == "demo" || account == nil || sessions == nil || ledger == nil || a.deps.loadFlexFile == nil {
		return nil
	}
	return func(ctx context.Context, alias string, day contracts.Day,
		ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		in := closedlegs.Input{Positions: ps}
		var err error
		if in.StatementDay, err = statementDay(ctx, a, ledger, alias); err == nil {
			in.Capture, in.CaptureDay, err = newestCapture(ctx, account, sessions, alias, day)
		}
		if err != nil {
			a.log.Warn("closed legs not checked, every ledger leg is held", "component", "ot", "error", causeText(err))
			return ps, nil
		}
		res := closedlegs.Classify(in)
		return res.Held, res.Closed
	}
}

// statementDay is the last day the statement covers: the newest day of an ok fetch of any login of flex.toml,
// or the newest trade day of the ledger of alias when that is later (an imported file). It is "" without an ok
// fetch. The file does not say which login serves alias, so the newest of all is taken: a day too late only
// holds more legs.
func statementDay(ctx context.Context, a *app, ledger store.OptionLedgerReader, alias string) (contracts.Day, error) {
	ff, err := a.deps.loadFlexFile(filepath.Join(a.getenv("OT_HOME"), flexFileName))
	if err != nil {
		return "", err
	}
	var last contracts.Day
	for _, l := range ff.Logins {
		for _, query := range l.TradeQueries {
			rec, ok, err := ledger.LatestOkFetch(ctx, l.Name, query)
			if err != nil {
				return "", err
			}
			if ok {
				last = max(last, rec.LastDay)
			}
		}
	}
	if last == "" {
		return "", nil
	}
	rows, err := ledger.FlexTradeRows(ctx, alias)
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		last = max(last, tradeDayOf(r.Attributes))
	}
	return last, nil
}

// newestCapture is the option rows of the newest capture of alias that has position rows, and its session day;
// the day is "" when none of the last session days has one.
func newestCapture(ctx context.Context, account store.AccountReader, sessions store.SessionDayReader, alias string,
	day contracts.Day) ([]compute.HeldOption, contracts.Day, error) {
	to, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return nil, "", err
	}
	from := contracts.Day(to.AddDate(0, 0, -captureLookbackDays).Format(time.DateOnly))
	cal, err := sessions.SessionDays(ctx, instrumentclass.CalendarUS, from, day)
	if err != nil {
		return nil, "", err
	}
	var days []string
	for _, s := range cal {
		if s.IsSession {
			days = append(days, s.SessionDay.Format(time.DateOnly))
		}
	}
	slices.Sort(days)
	for i, d := range slices.Backward(days) {
		if i < len(days)-captureProbe {
			break
		}
		rows, err := account.Positions(ctx, alias, d)
		if err != nil {
			return nil, "", err
		}
		if len(rows) > 0 {
			return heldOptions(rows), contracts.Day(d), nil
		}
	}
	return nil, "", nil
}

// heldOptions are the option rows of a capture, the right as its letter.
func heldOptions(rows []store.Position) []compute.HeldOption {
	var out []compute.HeldOption
	for _, p := range rows {
		if strings.EqualFold(p.SecType, "option") && p.Right != "" {
			out = append(out, compute.HeldOption{Underlying: p.Symbol, Right: strings.ToUpper(p.Right[:1]),
				Strike: p.Strike, Expiry: p.Expiry, Quantity: p.Quantity})
		}
	}
	return out
}

// tradeDayOf is the tradeDate of the attributes of a ledger row, "" when it has none that can be read.
func tradeDayOf(attributes string) contracts.Day {
	var a struct {
		TradeDate string `json:"tradeDate"`
	}
	if json.Unmarshal([]byte(attributes), &a) != nil {
		return ""
	}
	d, err := time.Parse("20060102", strings.ReplaceAll(a.TradeDate, "-", ""))
	if err != nil {
		return ""
	}
	return contracts.Day(d.Format(time.DateOnly))
}
