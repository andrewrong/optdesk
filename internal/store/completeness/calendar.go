package completeness

import "time"

// Calendar lists the days a dataset expects an observation and counts sessions for the publish lag.
type Calendar interface {
	// Sessions returns the session days in [from, to], ascending.
	Sessions(from, to ObservationDay) []ObservationDay
	// Shift returns the session n sessions after day (day itself need not be a session); n is at least 0.
	Shift(day ObservationDay, n int) ObservationDay
}

// WeekdayCalendar is the calendar of Monday to Friday, used by series that publish on every business day.
type WeekdayCalendar struct{}

func isWeekday(t time.Time) bool {
	return t.Weekday() != time.Saturday && t.Weekday() != time.Sunday
}

// Sessions implements Calendar.
func (WeekdayCalendar) Sessions(from, to ObservationDay) []ObservationDay {
	a, okA := from.Time()
	b, okB := to.Time()
	if !okA || !okB {
		return nil
	}
	var out []ObservationDay
	for t := a; !t.After(b); t = t.AddDate(0, 0, 1) {
		if isWeekday(t) {
			out = append(out, ObservationDay(t.Format(time.DateOnly)))
		}
	}
	return out
}

// Shift implements Calendar.
func (WeekdayCalendar) Shift(day ObservationDay, n int) ObservationDay {
	t, ok := day.Time()
	if !ok {
		return day
	}
	for n > 0 {
		t = t.AddDate(0, 0, 1)
		if isWeekday(t) {
			n--
		}
	}
	return ObservationDay(t.Format(time.DateOnly))
}
