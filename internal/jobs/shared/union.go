package shared

import (
	"context"
	"strings"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// unionSep joins the calendar ids of a union calendar id.
const unionSep = "+"

// UnionCalendarID is the id of the calendar that is the union of the calendars ids: one id alone is itself. A job whose
// data is shared by markets (the exchange rate) schedules on it; UnionCalendar answers for it.
func UnionCalendarID(ids []string) string { return strings.Join(ids, unionSep) }

// UnionCalendarIDs are the calendars a calendar id names: the id itself unless it is a union.
func UnionCalendarIDs(id string) []string { return strings.Split(id, unionSep) }

// UnionCalendar returns c that also answers for a union calendar id: a day is a session when it is one of any
// calendar of the union, and the session opens with the first open and closes with the last close of that day.
func UnionCalendar(c clock.Calendar) clock.Calendar { return unionCalendar{c} }

type unionCalendar struct{ clock.Calendar }

func (u unionCalendar) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	ids := UnionCalendarIDs(id)
	if len(ids) == 1 {
		return u.Calendar.Session(ctx, id, day)
	}
	out := clock.Session{CalendarID: id, Day: day}
	for _, one := range ids {
		s, err := u.Calendar.Session(ctx, one, day)
		if err != nil {
			return clock.Session{}, err
		}
		if !s.IsSession {
			continue
		}
		if !out.IsSession || s.OpenAt.Before(out.OpenAt) {
			out.OpenAt = s.OpenAt
		}
		if !out.IsSession || s.CloseAt.After(out.CloseAt) {
			out.CloseAt, out.EarlyClose = s.CloseAt, s.EarlyClose
		}
		out.IsSession = true
	}
	return out, nil
}

func (u unionCalendar) NextSession(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	ids := UnionCalendarIDs(id)
	if len(ids) == 1 {
		return u.Calendar.NextSession(ctx, id, day)
	}
	var first clock.Session
	for _, one := range ids {
		s, err := u.Calendar.NextSession(ctx, one, day)
		if err != nil {
			return clock.Session{}, err
		}
		if first.Day == "" || s.Day < first.Day {
			first = s
		}
	}
	// The union session of that day, which may open earlier or close later than the calendar that gave the day.
	return u.Session(ctx, id, first.Day)
}
