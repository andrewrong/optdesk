package liquidity_page

import (
	"fmt"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// monthDay writes a day for a reader, without the year, for example Dec 17. An unparsable day is returned as it is.
func monthDay(day contracts.Day) string {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return string(day)
	}
	return fmt.Sprintf(zhMonthDay, int(t.Month()), t.Day())
}

// dayText writes a day for a sentence of the page: with its year when the year is not the year of the page day.
func (b *build) dayText(day contracts.Day) string {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil || strings.HasPrefix(string(b.in.Day), fmt.Sprintf("%04d-", t.Year())) {
		return monthDay(day)
	}
	return fmt.Sprintf(zhYearMonthDay, t.Year(), int(t.Month()), t.Day())
}

// monthDayWeek is monthDay with the day of the week, for example Dec 23 (Wed).
func monthDayWeek(day contracts.Day) string {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return string(day)
	}
	return fmt.Sprintf(zhWeekdayFmt, monthDay(day), string([]rune(zhWeekdays)[t.Weekday()]))
}
