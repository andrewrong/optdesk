package today_page

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

const minus = "\u2212"

// signed writes v with its sign and the given decimals; a value that rounds to 0 has a plus.
func signed(v float64, places int) string {
	text := fmt.Sprintf("%.*f", places, math.Abs(v))
	if v < 0 && strings.Trim(text, "0.") != "" {
		return minus + text
	}
	return "+" + text
}

func round4(v float64) float64 { return math.Round(v*1e4) / 1e4 }

// dayText writes a day by month and day of month; an unreadable day is itself.
func dayText(d contracts.Day) string {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return string(d)
	}
	return fmt.Sprintf(textDay, int(t.Month()), t.Day())
}

// dateLine is the day with its weekday and, when the market is closed on it, the day it opens again.
func dateLine(today contracts.Day, sessions []contracts.SessionDay) string {
	t, err := time.Parse(time.DateOnly, string(today))
	if err != nil {
		return string(today)
	}
	line := dayText(today) + " " + weekdayText(t.Weekday())
	closed := false
	for _, s := range sessions {
		day := contracts.Day(s.SessionDay.Format(time.DateOnly))
		switch {
		case day == today:
			closed = !s.IsSession
		case closed && day > today && s.IsSession:
			return line + fmt.Sprintf(textClosed, dayText(day))
		}
	}
	return line
}

func weekdayText(d time.Weekday) string {
	return [...]string{textSunday, textMonday, textTuesday, textWednesday, textThursday, textFriday, textSaturday}[d]
}

// daysBetween is the calendar days from a to b, false when one is no day.
func daysBetween(a, b contracts.Day) (int, bool) {
	x, errX := time.Parse(time.DateOnly, string(a))
	y, errY := time.Parse(time.DateOnly, string(b))
	return int(y.Sub(x).Hours() / 24), errX == nil && errY == nil
}

// money writes a whole-number amount with separators, "$28,000".
func money(v float64) string {
	s := fmt.Sprintf("%.0f", math.Abs(v))
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return "$" + s
}

// price writes a price of a company: yen whole with separators, others with two decimals.
func price(v float64, currency string) string {
	if currency == instrumentclass.CurrencyJPY {
		return strings.TrimPrefix(money(v), "$") + suffixYen
	}
	s := fmt.Sprintf("%.2f", v)
	return strings.TrimSuffix(s, ".00")
}

func joinNames(names []string) string { return strings.Join(names, listSeparator) }

// withSign writes a decimal text with a sign and the minus of the page.
func withSign(text string) string {
	switch {
	case text == "":
		return textNoData
	case strings.HasPrefix(text, "-"):
		return minus + text[1:]
	}
	return "+" + strings.TrimPrefix(text, "+")
}
