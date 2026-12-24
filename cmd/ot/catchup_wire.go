package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/accountcapture"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Design: docs/design/auto-catch-up.md (R-optdesk-88): the contracts of the store-driven catch-up pass.

// sessionCalendar adapts the session calendar of the clock to the calendar of a completeness contract. A calendar
// that cannot answer gives no session, so a failed read never makes a key expected; the failure is logged at WARN with
// the dataset, so it is never silent.
type sessionCalendar struct {
	cal     clock.Calendar
	id      string
	dataset string
	log     *slog.Logger
}

func (c sessionCalendar) warn(err error) {
	c.log.Warn("catch-up calendar read failed", "component", "ot", "dataset", c.dataset, "calendar", c.id,
		"error", err.Error())
}

func (c sessionCalendar) sessions(ctx context.Context, from, to completeness.ObservationDay) []completeness.ObservationDay {
	f, ok1 := from.Time()
	t, ok2 := to.Time()
	if !ok1 || !ok2 {
		return nil
	}
	var out []completeness.ObservationDay
	for d := f; !d.After(t); d = d.AddDate(0, 0, 1) {
		if ctx.Err() != nil {
			return nil // the caller stopped; a cancelled read is not a calendar failure
		}
		day := d.Format(time.DateOnly)
		s, err := c.cal.Session(ctx, c.id, contracts.Day(day))
		if err != nil {
			c.warn(err)
			return nil
		}
		if s.IsSession {
			out = append(out, completeness.ObservationDay(day))
		}
	}
	return out
}

func (c sessionCalendar) shift(ctx context.Context, day completeness.ObservationDay, n int) completeness.ObservationDay {
	cur := contracts.Day(day)
	for range n {
		if ctx.Err() != nil {
			return day
		}
		s, err := c.cal.NextSession(ctx, c.id, cur)
		if err != nil {
			c.warn(err)
			return day
		}
		cur = s.Day
	}
	return completeness.ObservationDay(cur)
}

// contract is c as the calendar of a completeness contract, reading under ctx.
func (c sessionCalendar) contract(ctx context.Context) completeness.Calendar {
	return completeness.FuncCalendar{
		SessionsFn: func(from, to completeness.ObservationDay) []completeness.ObservationDay {
			return c.sessions(ctx, from, to)
		},
		ShiftFn: func(day completeness.ObservationDay, n int) completeness.ObservationDay {
			return c.shift(ctx, day, n)
		},
	}
}

// Datasets of the catch-up contracts, named in the calendar log lines.
const (
	barsDataset           = "obs.price_bar"
	fxDataset             = "obs.fx_rate"
	accountCaptureDataset = "account.capture"
)

// catchUpContracts are the contracts of the datasets that bars_refresh, fx_refresh and account_capture write.
func catchUpContracts(ctx context.Context, log *slog.Logger, cal clock.Calendar, watch []jobs.WatchEntry) ([]completeness.Contract, error) {
	cs, _, err := catchUpContractCalendars(ctx, log, cal, watch)
	return cs, err
}

// catchUpContractCalendars is catchUpContracts with the session calendar id of each contract, by index. Each
// contract asks byID for its calendar once, in the order the contracts are returned, so the ids are recorded there.
func catchUpContractCalendars(ctx context.Context, log *slog.Logger, cal clock.Calendar, watch []jobs.WatchEntry,
) ([]completeness.Contract, []string, error) {
	var ids []string
	byID := func(dataset string) func(id string) completeness.Calendar {
		return func(id string) completeness.Calendar {
			ids = append(ids, id)
			return sessionCalendar{cal: cal, id: id, dataset: dataset, log: log}.contract(ctx)
		}
	}
	out, err := barsrefresh.Contracts(watch, byID(barsDataset))
	if err != nil {
		return nil, nil, fmt.Errorf("bars contracts: %w", err)
	}
	fx, err := fxrefresh.Contract(byID(fxDataset)(fxCalendarID()))
	if err != nil {
		return nil, nil, fmt.Errorf("fx contract: %w", err)
	}
	acct, err := accountcapture.Contract(byID(accountCaptureDataset)(calUS))
	if err != nil {
		return nil, nil, fmt.Errorf("account contract: %w", err)
	}
	return append(out, fx, acct), ids, nil
}

// startContractPass turns on the store-driven pass of the console host and returns the contracts it reads; a nil
// host or source, or contracts that do not build, leave the cell-based pass and return nil.
func startContractPass(ctx context.Context, a *app, host *consoleHost, src observationSource, sl store.SchedulerLedger, cal clock.Calendar,
	every time.Duration, parallel int) []completeness.Contract {
	if host == nil || src == nil || cal == nil {
		return nil
	}
	cs, ids, err := catchUpContractCalendars(ctx, a.log, cal, pageWatch(a))
	if err != nil {
		a.log.Warn("catch-up contracts not built", "component", "ot", "status", "failed")
		return nil
	}
	p := contractPass{contracts: cs, calendars: ids, obs: src, gaps: sl, sessions: cal, permanentEvery: every,
		scanParallel: parallel}
	if led, ok := sl.(scanLedger); ok {
		p.scanLedger = led
	}
	host.setContractPass(p)
	return cs
}
