package structures_page

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

const (
	dayLayout    = "2006-01-02"
	routePrefix  = "/options/structures/"
	maxTextRunes = 200
)

var (
	decimalPattern = regexp.MustCompile(`^(-?)([0-9]+)(?:\.([0-9]+))?$`)
	numberPattern  = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)
)

var errBadDecimal = errors.New("structures_page: bad decimal text")

// percentText writes the stored ratio text "0.123456" as "12.3%" (the shared text of every page).
func percentText(text string) (string, error) {
	if !decimalPattern.MatchString(text) {
		return "", errBadDecimal
	}
	return shared.PercentText(text)
}

// numberLiteral is the stored decimal text as a JSON number, when the text is one.
func numberLiteral(text string) (json.Number, bool) {
	if !numberPattern.MatchString(text) {
		return "", false
	}
	return json.Number(text), true
}

// shiftDay is the calendar day n days after day (n may be negative); it is day arithmetic on the date text.
func shiftDay(day contracts.Day, n int) (contracts.Day, error) {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return "", err
	}
	return contracts.Day(t.AddDate(0, 0, n).Format(dayLayout)), nil
}

// midnight is the start of day in zone as an RFC 3339 text.
func midnight(day contracts.Day, zone *time.Location) (string, error) {
	t, err := time.ParseInLocation(dayLayout, string(day), zone)
	if err != nil {
		return "", err
	}
	return t.Format(time.RFC3339), nil
}

// hrefOf is the detail route of a structure id, path-escaped (Decision 5).
func hrefOf(id string) string { return routePrefix + url.PathEscape(id) }

// clip keeps a text within the schema's 200 characters.
func clip(s string) string {
	r := []rune(s)
	if len(r) <= maxTextRunes {
		return s
	}
	return string(r[:maxTextRunes-1]) + "…"
}
