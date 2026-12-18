package option_candidates_page

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

// Session is the part of a trading-calendar session the page reads: whether the day trades and its open.
type Session struct {
	IsSession bool
	OpenAt    time.Time
}

// SessionCalendar is the trading calendar (the shape of clock.Calendar.Session, without its other fields).
type SessionCalendar interface {
	Session(ctx context.Context, calendarID string, day contracts.Day) (Session, error)
}

// The calendar and the job offset (job.toml, job_jp.toml: five minutes after the open) of each market.
const (
	runAfterOpen  = 5 * time.Minute
	expectedScans = 14 // calendar days searched back for a session whose run has passed
)

// expectedDayOf is the day the rows of group s should have at time at: the latest session of its market whose
// scheduled run (open + 5 minutes) has passed, so a weekend, a holiday or the time before the run falls back to
// the session before. With no calendar, or when it cannot tell, it is the build day.
func expectedDayOf(ctx context.Context, c Config, s groupSpec, buildDay contracts.Day, at time.Time) contracts.Day {
	if c.Calendar == nil {
		return buildDay
	}
	id, zone := instrumentclass.CalendarUS, "America/New_York"
	if s.currency == currencyJPY {
		id, zone = instrumentclass.CalendarJP, jpZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return buildDay
	}
	// start from the local date of the market, one day ahead for a zone that is behind the build day
	d := contracts.Day(at.In(loc).Format(dayLayout))
	for i := 0; i <= expectedScans; i++ {
		sess, err := c.Calendar.Session(ctx, id, d)
		if err != nil {
			return buildDay
		}
		if sess.IsSession && !at.Before(sess.OpenAt.Add(runAfterOpen)) {
			return d
		}
		if d, err = daysBack(d, 1); err != nil {
			return buildDay
		}
	}
	return buildDay
}
