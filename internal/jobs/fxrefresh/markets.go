package fxrefresh

import (
	"errors"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// WithCalendars makes j, a job built by New or NewIntraday, follow the union of the market calendars ids: the rate is
// data of every market, so it is kept for each day any of them has a session. fx_refresh then runs after the last
// close of the day, fx_intraday refreshes every interval while any market is in session. cal answers the sessions of
// each id; the scheduler schedules the job on shared.UnionCalendarID(ids), which shared.UnionCalendar answers. It
// returns j.
func WithCalendars(j contracts.Job, cal clock.Calendar, ids []string) (contracts.Job, error) {
	if len(ids) == 0 || cal == nil || slices.Contains(ids, "") {
		return nil, errors.New("fxrefresh: calendars need a calendar and at least one id")
	}
	union := shared.UnionCalendarID(ids)
	switch jb := j.(type) {
	case *job:
		jb.m.Schedule.Calendar = union
		return jb, nil
	case *intradayJob:
		return jb.withCalendars(cal, ids, union)
	}
	return nil, errors.New("fxrefresh: calendars need a job built by New or NewIntraday")
}

func (j *intradayJob) withCalendars(cal clock.Calendar, ids []string, union string) (contracts.Job, error) {
	sched, err := shared.ParseSchedule("fxrefresh", shared.ScheduleTable{
		Calendar: union, Anchor: shared.AnchorOpen, Offset: "0s", RunBound: j.m.Schedule.RunBound,
	})
	if err != nil {
		return nil, err
	}
	j.sched, j.cal, j.calIDs = sched, cal, slices.Clone(ids)
	// The starts run through the day after the first open; one outside every session finds no slot and asks nothing.
	j.m.SpanMinutes = 24*60 - j.m.IntervalMinutes
	return j, nil
}

// unionCalendar is the completeness calendar whose sessions are those of any of cals.
type unionCalendar []completeness.Calendar

func (u unionCalendar) Sessions(from, to completeness.ObservationDay) []completeness.ObservationDay {
	var out []completeness.ObservationDay
	for _, c := range u {
		for _, d := range c.Sessions(from, to) {
			if !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Shift is the session n sessions after day in the union: the days are walked one by one, as no calendar says how far
// the next one is.
func (u unionCalendar) Shift(day completeness.ObservationDay, n int) completeness.ObservationDay {
	t, ok := day.Time()
	if !ok || n <= 0 {
		return day
	}
	for range 366 {
		t = t.AddDate(0, 0, 1)
		d := completeness.ObservationDay(t.Format(time.DateOnly))
		if len(u.Sessions(d, d)) == 0 {
			continue
		}
		if n--; n == 0 {
			return d
		}
	}
	return day
}
