package option_result_page

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// Texts of the page. Option terms stay English, other text is Chinese.
const (
	pageTitle  = zhLit01
	noReader   = "No reader: cannot show" // stays English: cmd/ot pins it (issue #3781, left out d)
	gapText    = "—"
	dayLayout  = "2006-01-02"
	timeLayout = "2006-01-02T15:04:05-07:00"
)

var (
	idPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	decPattern = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)
)

// number is the decimal text s as a JSON number, written as it is (no float is involved).
func number(s string) (json.Number, error) {
	if !decPattern.MatchString(s) {
		return "", fmt.Errorf("option_result_page: %q is not a decimal", s)
	}
	return json.Number(s), nil
}

// percent is the decimal text s moved two places to the right with a percent sign, rounded half away from zero
// to one decimal, a negative with U+2212 (no sign for a zero result).
func percent(s string) (string, error) {
	if !decPattern.MatchString(s) {
		return "", fmt.Errorf("option_result_page: %q is not a decimal", s)
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return "", fmt.Errorf("option_result_page: %q is not a decimal", s)
	}
	r := d.Mul(decimal.NewFromInt(100)).Round(1)
	out := r.Abs().StringFixed(1) + "%"
	if r.IsNegative() {
		out = "−" + out
	}
	return out, nil
}

// moneyText is the decimal text s as money of currency: "$" or "¥" (another currency its code and a space), the
// integer part grouped by thousands, two decimals rounded half away from zero, a negative with U+2212 before the
// symbol and no sign for a zero result. A text that is not a decimal is returned unchanged.
func moneyText(s, currency string) string {
	if !decPattern.MatchString(s) {
		return s
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return s
	}
	r := d.Round(2)
	whole, frac, _ := strings.Cut(r.Abs().StringFixed(2), ".")
	var b strings.Builder
	b.WriteString(shared.GroupDigits(whole))
	sym := currency + " "
	switch currency {
	case instrumentclass.CurrencyUSD:
		sym = "$"
	case instrumentclass.CurrencyJPY:
		sym = "¥"
	}
	out := sym + b.String() + "." + frac
	if r.IsNegative() {
		out = "−" + out
	}
	return out
}

// priceText is the decimal text s as a price of currency: like moneyText, but JPY has no decimals (a yen price is
// whole yen). A text that is not a decimal is returned unchanged.
func priceText(s, currency string) string {
	out := moneyText(s, currency)
	if currency == instrumentclass.CurrencyJPY {
		return strings.TrimSuffix(out, ".00")
	}
	return out
}

// orGap is s,or the gap text when s is "".
func orGap(s string) string {
	if s == "" {
		return gapText
	}
	return s
}

// count is the number of positions that ended with status, as text; no ending of it is 0.
func count(ends []ending, status string) string {
	for _, e := range ends {
		if e.status == status {
			return strconv.Itoa(e.count)
		}
	}
	return "0"
}

// ending is the part of a result ending the page reads.
type ending struct {
	status, realized string
	count            int
}

// stamp is t in zone as the text of generated_at.
func stamp(t time.Time, zone *time.Location) string { return t.In(zone).Format(timeLayout) }

func itoa(n int) string { return strconv.Itoa(n) }

// statusTexts is the Chinese word of the way a position ended.
var statusTexts = map[string]string{"closed": zhLit02, "expired": zhLit03, "assigned": zhLit04}

// statusText is the Chinese word of an ending; an unknown ending is shown as it is.
func statusText(status string) string {
	if text, ok := statusTexts[status]; ok {
		return text
	}
	return status
}
