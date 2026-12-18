package liquidity_page

import (
	"cmp"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// A calendar day is a day on which the money market is known to move for a reason of the calendar: the last
// weekday of a month, of a quarter, or a day of corporate tax payment. The rules are the ones of the page
// design: tax days are 1/15, 4/15, 6/15, 9/15 and 12/15, moved to the next weekday; the last calendar day of a
// month is moved back to the previous weekday.
const (
	kindMonthEnd   = "month_end"
	kindQuarterEnd = "quarter_end"
	kindTaxDay     = "tax_day"
)

type calDay struct {
	Day  contracts.Day
	Kind string
}

func weekday(t time.Time, step int) time.Time {
	for t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
		t = t.AddDate(0, 0, step)
	}
	return t
}

func isTaxMonth(m time.Month) bool { return slices.Contains([]time.Month{1, 4, 6, 9, 12}, m) }

// calendarDays are the calendar days from..to inclusive, ascending.
func calendarDays(from, to time.Time) []calDay {
	var out []calDay
	for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(to); m = m.AddDate(0, 1, 0) {
		end := weekday(m.AddDate(0, 1, -1), -1)
		kind := kindMonthEnd
		if m.Month()%3 == 0 {
			kind = kindQuarterEnd
		}
		out = append(out, calDay{dayOf(end), kind})
		if isTaxMonth(m.Month()) {
			out = append(out, calDay{dayOf(weekday(m.AddDate(0, 0, 14), 1)), kindTaxDay})
		}
	}
	f, t := dayOf(from), dayOf(to)
	out = slices.DeleteFunc(out, func(c calDay) bool { return c.Day < f || c.Day > t })
	slices.SortFunc(out, func(a, b calDay) int {
		if a.Day != b.Day {
			return cmp.Compare(a.Day, b.Day)
		}
		return cmp.Compare(a.Kind, b.Kind)
	})
	return out
}

func kindOf(days []calDay, day contracts.Day) (string, bool) {
	for _, c := range days {
		if c.Day == day {
			return c.Kind, true
		}
	}
	return "", false
}

// kindWords says a calendar kind in plain words.
func kindWords(kind string) string {
	switch kind {
	case kindMonthEnd:
		return zhKindWords1
	case kindQuarterEnd:
		return zhKindWords2
	case kindTaxDay:
		return zhKindWords3
	}
	return zhKindWords4
}
