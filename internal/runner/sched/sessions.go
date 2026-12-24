package sched

import (
	"context"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// roundCalendar is the calendar of one refresh: it asks Session once per calendar and day and
// answers the same, error included, for the rest of the round. It is used by one goroutine and
// dropped with the round.
type roundCalendar struct {
	clock.Calendar
	seen map[sessionKey]sessionAnswer
}

type sessionKey struct {
	calendarID string
	day        contracts.Day
}

type sessionAnswer struct {
	session clock.Session
	err     error
}

func newRoundCalendar(cal clock.Calendar) roundCalendar {
	return roundCalendar{Calendar: cal, seen: map[sessionKey]sessionAnswer{}}
}

func (r roundCalendar) Session(ctx context.Context, calendarID string, day contracts.Day) (clock.Session, error) {
	k := sessionKey{calendarID, day}
	a, ok := r.seen[k]
	if !ok {
		a.session, a.err = r.Calendar.Session(ctx, calendarID, day)
		r.seen[k] = a
	}
	return a.session, a.err
}
