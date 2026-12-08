package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/broker/grpcbroker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/clock/ibkrhours"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/calendarhours"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
	"github.com/andrewrong/optdesk/internal/store/hoursnoticepg"
)

// Design: docs/design/ot-wire-split.md#Decisions 2 and 7.

func init() {
	registerJob(jobFamily{
		id: "calendar_refresh", order: 80,
		build: func(_ context.Context, _ *app, jc *jobCtx) (contracts.Job, string, error) {
			j, err := jc.f.calendarRefresh()
			return j, "", err
		},
	})
}

// Design: docs/design/calendar-ibkr-hours.md#8 ot-wire-calendar-hours (Decisions 6, 7, 8 and 9).

// openHoursNotices opens the hours-notice store with the master line; a package variable so that the tests, which
// have no database, install a fake in an init().
var openHoursNotices = func(ctx context.Context, dsn string) (hoursnotice.Store, error) {
	st, err := hoursnoticepg.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return st, nil
}

// The ids of the two calendar_hours jobs.
const (
	jobCalendarHoursUS = "calendar_hours_us"
	jobCalendarHoursJP = "calendar_hours_jp"
)

// hoursFamilies are the two calendar_hours families: job id, market and order.
var hoursFamilies = []struct {
	id, market string
	order      int
}{{jobCalendarHoursUS, instrumentclass.CalendarUS, 85}, {jobCalendarHoursJP, instrumentclass.CalendarJP, 86}}

// calendarHours builds the job of the family id over the loader store as the session source, b and the notice store.
func (f jobFactory) calendarHours(id string, b broker.Broker, st hoursnotice.Store, log *slog.Logger) (contracts.Job, error) {
	for _, h := range hoursFamilies {
		if h.id == id {
			return calendarhours.New(h.market, b, f.loader, ibkrhours.New(), st, f.clk, log)
		}
	}
	return nil, fmt.Errorf("calendar_hours: unknown job %s", id)
}

func init() {
	for _, h := range hoursFamilies {
		registerJob(jobFamily{
			id: h.id, order: h.order,
			// A job whose line is empty is left out whatever the broker does, so the broker reason is for a set line only.
			startOff: func(cfg runOnceConfig, brokerUp bool) string {
				if cfg.masterDSN == "" {
					return ""
				}
				return brokerDownOff(cfg, brokerUp)
			},
			build: func(ctx context.Context, a *app, jc *jobCtx) (contracts.Job, string, error) {
				st := jc.hoursStore(ctx, a, h.id)
				if st == nil {
					return nil, "", nil
				}
				j, err := jc.f.calendarHours(h.id, jc.brk, st, a.log)
				if err != nil {
					return nil, "", fmt.Errorf("build %s job failed: %w", h.id, err)
				}
				return j, "", nil
			},
		})
	}
}

// hoursStore is the notice store the two calendar_hours families share: opened once with the master line and closed
// through extra. An empty line or a failed open gives nil and one Warn line that names the job and the line, never
// the DSN; the job is then left out.
func (jc *jobCtx) hoursStore(ctx context.Context, a *app, id string) hoursnotice.Store {
	f := jc.f
	if !f.hoursTried {
		f.hoursTried = true
		if jc.cfg.masterDSN != "" {
			if st, err := openHoursNotices(ctx, jc.cfg.masterDSN); err == nil {
				jc.extra.addCloser(st)
				f.hours = st
			}
		}
	}
	if f.hours == nil {
		status := "open of the notice store with " + store.DSNEnvMaster + " failed"
		if jc.cfg.masterDSN == "" {
			status = store.DSNEnvMaster + " is not set"
		}
		a.log.Warn("calendar hours job not wired", "component", "ot", "job", id, "status", status)
	}
	return f.hours
}

// envCalendarSocket names the optional line of .env that sets the Unix socket of the pyside CalendarService; without
// it calendar_refresh dials the broker socket $OT_HOME/run/ibkr.sock.
const envCalendarSocket = "OT_CALENDAR_SOCKET"

// newCalendarSourceFunc builds the session source over the socket at the path (grpcbroker.NewCalendarSource).
type newCalendarSourceFunc func(socketPath string) clock.SessionSource

// newCalendarSource adapts grpcbroker.NewCalendarSource to newCalendarSourceFunc.
func newCalendarSource(socketPath string) clock.SessionSource {
	return grpcbroker.NewCalendarSource(socketPath)
}

// calendarSocketPath is the socket calendar_refresh dials: the line OT_CALENDAR_SOCKET, else the broker socket.
func (c runOnceConfig) calendarSocketPath() string {
	if c.calendarSocket != "" {
		return c.calendarSocket
	}
	return c.socketPath
}

// calendarRefresh builds calendar_refresh over the loader store; the session source asks the CalendarService of
// pyside. It is lazy: nothing is dialed or read here, so a pyside that is down or absent never stops the build.
func (f jobFactory) calendarRefresh() (contracts.Job, error) {
	src := f.d.newCalendarSource(f.calendarSocket)
	// The log handler passes only the keys of profile.logFields, so the change is one value of "status".
	obs := func(c clock.SessionDayChange) {
		f.log.Info("calendar change", "component", "ot", "job", "calendar_refresh",
			"status", fmt.Sprintf("day=%s before=[%s] after=[%s]", c.Day, describeDay(c.Before), describeDay(c.After)))
	}
	j, err := f.d.newCalendarRefresh(src, f.loader, f.d.newDiffer(), f.clk, obs)
	if err != nil {
		return nil, fmt.Errorf("build calendar_refresh job failed: %w", err)
	}
	return j, nil
}

// describeDay renders one session-day row for the log; nil is "none" (the day is absent on that side).
func describeDay(d *contracts.SessionDay) string {
	if d == nil {
		return "none"
	}
	return fmt.Sprintf("session=%t early_close=%t open=%s close=%s", d.IsSession, d.EarlyClose,
		d.OpenAt.UTC().Format(time.RFC3339), d.CloseAt.UTC().Format(time.RFC3339))
}
