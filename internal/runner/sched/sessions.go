package sched

import (
	"context"
	"maps"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// memoCalendar is the calendar of the refreshes: it asks Session once per calendar and day and
// answers the same, error included, until forgetErrors or until it is dropped. It is used by one
// goroutine.
type memoCalendar struct {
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

func newMemoCalendar(cal clock.Calendar) memoCalendar {
	return memoCalendar{Calendar: cal, seen: map[sessionKey]sessionAnswer{}}
}

func (m memoCalendar) Session(ctx context.Context, calendarID string, day contracts.Day) (clock.Session, error) {
	k := sessionKey{calendarID, day}
	a, ok := m.seen[k]
	if !ok {
		a.session, a.err = m.Calendar.Session(ctx, calendarID, day)
		m.seen[k] = a
	}
	return a.session, a.err
}

// forgetErrors drops the failed answers, so they are asked again.
func (m memoCalendar) forgetErrors() {
	maps.DeleteFunc(m.seen, func(_ sessionKey, a sessionAnswer) bool { return a.err != nil })
}
