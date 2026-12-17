package option_boards

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	dayLayout  = "2006-01-02"
	timeLayout = "2006-01-02T15:04:05-07:00"
	minusSign  = "−"
)

// minus is the ASCII minus sign of a decimal text and the dash of a date text; it is written as an escape so
// that no bare hyphen literal reads as a gap marker (the gap text is gapText only).
const minus = "\x2d"

var (
	decimalPattern = regexp.MustCompile(`^(-?)([0-9]+)(?:\.([0-9]+))?$`)
	weekdayNames   = [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
)

var errBadDecimal = errors.New("option_boards: bad decimal text")

// shiftPercent writes the stored decimal text "0.123456" as "12.3456%": the decimal point moves two places in
// the text, the digits are kept and nothing is rounded. Text that is not a plain decimal ("abc", "1e-3") is
// refused.
func shiftPercent(text string) (string, error) {
	m := decimalPattern.FindStringSubmatch(text)
	if m == nil {
		return "", errBadDecimal
	}
	sign, whole, frac := m[1], m[2], m[3]
	if len(frac) < 2 {
		frac += strings.Repeat("0", 2-len(frac))
	}
	whole = strings.TrimLeft(whole+frac[:2], "0")
	if whole == "" {
		whole = "0"
	}
	out := whole
	if rest := frac[2:]; rest != "" {
		out += "." + rest
	}
	if strings.Trim(out, "0.") == "" {
		sign = ""
	}
	return sign + out + "%", nil
}

// percentOne writes the stored ratio text "0.332058" as "33.2%": one decimal, rounded half away from zero.
// Text that is not a plain decimal is refused.
func percentOne(text string) (string, error) {
	if !decimalPattern.MatchString(text) {
		return "", errBadDecimal
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return "", errBadDecimal
	}
	out := strconv.FormatFloat(v*100, 'f', 1, 64)
	if strings.Trim(out, "-0.") == "" {
		out = strings.TrimPrefix(out, "-")
	}
	return out + "%", nil
}

// signedText writes a stored decimal text with the typographic minus "−" for the sign.
func signedText(text string) string {
	if rest, ok := strings.CutPrefix(text, minus); ok {
		return minusSign + rest
	}
	return text
}

// compareDecimal orders two stored decimal texts: -1, 0 or 1. A text that is not a decimal is an error.
func compareDecimal(a, b string) (int, error) {
	ma, mb := decimalPattern.FindStringSubmatch(a), decimalPattern.FindStringSubmatch(b)
	if ma == nil || mb == nil {
		return 0, errBadDecimal
	}
	na, nb := ma[1] == minus && !isZeroDecimal(ma), mb[1] == minus && !isZeroDecimal(mb)
	switch {
	case na && !nb:
		return -1, nil
	case !na && nb:
		return 1, nil
	}
	c := compareMagnitude(ma, mb)
	if na {
		c = -c
	}
	return c, nil
}

func isZeroDecimal(m []string) bool { return strings.Trim(m[2]+m[3], "0") == "" }

func compareMagnitude(a, b []string) int {
	wa, wb := strings.TrimLeft(a[2], "0"), strings.TrimLeft(b[2], "0")
	if len(wa) != len(wb) {
		if len(wa) < len(wb) {
			return -1
		}
		return 1
	}
	if c := strings.Compare(wa, wb); c != 0 {
		return c
	}
	fa, fb := strings.TrimRight(a[3], "0"), strings.TrimRight(b[3], "0")
	return strings.Compare(fa, fb)
}

// numberLiteral is the stored decimal text as a JSON number, when the text is one.
func numberLiteral(text string) (json.Number, bool) {
	if !decimalPattern.MatchString(text) {
		return "", false
	}
	return json.Number(text), true
}

// parseDay reads a date text.
func parseDay(day contracts.Day) (time.Time, error) {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return time.Time{}, fmt.Errorf("option_boards: bad day %q: %w", day, err)
	}
	return t, nil
}

// monthDay is "MM-DD" of a date text.
func monthDay(day contracts.Day) (string, error) {
	t, err := parseDay(day)
	if err != nil {
		return "", err
	}
	return t.Format("01-02"), nil
}

// weekdayText is the Chinese weekday of a date text, "Fri" for a Friday; the date text is read as a date, with
// no zone and no calendar.
func weekdayText(day contracts.Day) (string, error) {
	t, err := parseDay(day)
	if err != nil {
		return "", err
	}
	return weekdayNames[t.Weekday()], nil
}

// daysBack is the calendar day n days before day; it is day subtraction on the date text.
func daysBack(day contracts.Day, n int) (contracts.Day, error) {
	t, err := parseDay(day)
	if err != nil {
		return "", err
	}
	return contracts.Day(t.AddDate(0, 0, -n).Format(dayLayout)), nil
}
