package positionmarks

import (
	"errors"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// WithMarket makes j, a job built by New, the instance of one market: it runs under m.ID on the calendar and offset
// of m, takes the day of the zone of m, and marks only the positions whose instrument m takes, so it writes no row
// for a position of another market and leaves that market's marks of the day as they are. It returns j.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || m.ID == "" || m.Calendar == "" {
		return nil, errors.New("positionmarks: a market needs a job built by New, an id and a calendar")
	}
	loc, err := time.LoadLocation(m.Zone)
	if err != nil {
		return nil, errors.New("positionmarks: the zone of the market is unknown")
	}
	jb.m.ID, jb.loc, jb.scope = m.ID, loc, &m
	return jb, nil
}

// ownPositions are the positions of ps that the job marks: all of them for a job of every market.
func (j *job) ownPositions(ps []store.Position) []store.Position {
	if j.scope == nil {
		return ps
	}
	out := make([]store.Position, 0, len(ps))
	for _, p := range ps {
		if j.scope.Takes(calendarOfPosition(p)) {
			out = append(out, p)
		}
	}
	return out
}

// calendarOfPosition is the calendar of the market of a position; "" when instrumentclass cannot place it.
func calendarOfPosition(p store.Position) string {
	c, err := classOf(p)
	if err != nil {
		return ""
	}
	return instrumentclass.CalendarOfMarket(c.Market)
}

// LiveUntil is the last instant of day in the zone of the instance: Run reads the quotes of this moment and marks
// them under the day of the clock, so a key asked for after that day ended is not run and the runner records it
// unfillable(window_passed) (runner.Live).
func (j *job) LiveUntil(day, _ string) (time.Time, bool) {
	d, err := time.ParseInLocation(time.DateOnly, day, j.loc)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(d.Year(), d.Month(), d.Day()+1, 0, 0, 0, 0, j.loc).Add(-time.Nanosecond), true
}
