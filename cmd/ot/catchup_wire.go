package main

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/accountcapture"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Design: docs/design/auto-catch-up.md (R-optdesk-88): the contracts of the store-driven catch-up pass.

// sessionCalendar adapts the session calendar of the clock to the calendar of a completeness contract. A calendar
// that cannot answer gives no session, so a failed read never makes a key expected.
type sessionCalendar struct {
	cal clock.Calendar
	id  string
}

func (c sessionCalendar) sessions(from, to completeness.ObservationDay) []completeness.ObservationDay {
	f, ok1 := from.Time()
	t, ok2 := to.Time()
	if !ok1 || !ok2 {
		return nil
	}
	var out []completeness.ObservationDay
	for d := f; !d.After(t); d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		s, err := c.cal.Session(context.Background(), c.id, contracts.Day(day))
		if err != nil {
			return nil
		}
		if s.IsSession {
			out = append(out, completeness.ObservationDay(day))
		}
	}
	return out
}

func (c sessionCalendar) shift(day completeness.ObservationDay, n int) completeness.ObservationDay {
	cur := contracts.Day(day)
	for range n {
		s, err := c.cal.NextSession(context.Background(), c.id, cur)
		if err != nil {
			return day
		}
		cur = s.Day
	}
	return completeness.ObservationDay(cur)
}

// catchUpContracts are the contracts of the datasets that bars_refresh, fx_refresh and account_capture write.
func catchUpContracts(cal clock.Calendar) ([]completeness.Contract, error) {
	byID := func(id string) completeness.Calendar {
		c := sessionCalendar{cal: cal, id: id}
		return completeness.FuncCalendar{SessionsFn: c.sessions, ShiftFn: c.shift}
	}
	us := byID(calUS)
	out, err := barsrefresh.Contracts(nil, byID)
	if err != nil {
		return nil, fmt.Errorf("bars contracts: %w", err)
	}
	fx, err := fxrefresh.Contract(us)
	if err != nil {
		return nil, fmt.Errorf("fx contract: %w", err)
	}
	acct, err := accountcapture.Contract(us)
	if err != nil {
		return nil, fmt.Errorf("account contract: %w", err)
	}
	return append(out, fx, acct), nil
}

// startContractPass turns on the store-driven pass of the console host and returns the contracts it reads; a nil
// host or source, or contracts that do not build, leave the cell-based pass and return nil.
func startContractPass(a *app, host *consoleHost, src observationSource, sl store.SchedulerLedger, cal clock.Calendar,
	every time.Duration, parallel int) []completeness.Contract {
	if host == nil || src == nil || cal == nil {
		return nil
	}
	cs, err := catchUpContracts(cal)
	if err != nil {
		a.log.Warn("catch-up contracts not built", "component", "ot", "status", "failed")
		return nil
	}
	p := contractPass{contracts: cs, obs: src, gaps: sl, sessions: cal, permanentEvery: every,
		scanParallel: parallel}
	if led, ok := sl.(scanLedger); ok {
		p.scanLedger = led
	}
	host.setContractPass(p)
	return cs
}
