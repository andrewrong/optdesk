package company_page

import (
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

var (
	hundred      = decimal.NewFromInt(100)
	ten          = decimal.NewFromInt(10)
	wholeFrom    = decimal.NewFromInt(20)
	hundredM     = decimal.NewFromInt(100_000_000)
	reviewSpread = decimal.RequireFromString("0.20") // the gap of neutral value and fair price past which to review
)

// number parses decimal text; ok is false for "" and any other text that is no number.
func number(s string) (decimal.Decimal, bool) {
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

// fixed writes d with places digits and thousands separators.
func fixed(d decimal.Decimal, places int32) string {
	text := d.Abs().StringFixed(places)
	whole, frac, has := strings.Cut(text, ".")
	out := shared.GroupDigits(whole)
	if has {
		out += "." + frac
	}
	if d.IsNegative() && !d.Round(places).IsZero() {
		out = "-" + out
	}
	return out
}

// priceDigits are the fraction digits of a traded price where it is not two: yen has none.
var priceDigits = map[string]int32{"JPY": 0}

// closeText writes a traded price in the company's currency.
func closeText(s, currency string) string {
	d, ok := number(s)
	if !ok {
		return ""
	}
	places, ok := priceDigits[currency]
	if !ok {
		places = 2
	}
	return fixed(d, places)
}

// line writes a price line or a value: whole above 20, else two digits.
func line(s string) string {
	d, ok := number(s)
	if !ok {
		return ""
	}
	if d.Abs().LessThan(wholeFrom) {
		return fixed(d, 2)
	}
	return fixed(d, 0)
}

// percent writes a decimal fraction as a percentage, one digit under 10%.
func percent(d decimal.Decimal) string {
	p := d.Mul(hundred).Abs()
	if p.LessThan(ten) {
		return fixed(p, 1) + "%"
	}
	return fixed(p, 0) + "%"
}

// wholePercent writes a distance between prices with no fraction.
func wholePercent(d decimal.Decimal) string { return fixed(d.Mul(hundred).Abs(), 0) + "%" }

func percentText(s string) string {
	d, ok := number(s)
	if !ok {
		return ""
	}
	sign := ""
	if d.IsNegative() {
		sign = "-"
	}
	return sign + percent(d)
}

// trimmedPercent writes a set rate, such as a growth assumption, without a ".0".
func trimmedPercent(s string) string { return strings.Replace(percentText(s), ".0%", "%", 1) }

// hundredMillions writes an amount in hundreds of millions, without the unit.
func hundredMillions(d decimal.Decimal) string {
	v := d.Div(hundredM)
	if v.Abs().LessThan(ten) {
		return fixed(v, 1)
	}
	return fixed(v, 0)
}

func (c *company) currencyName() string {
	if n, ok := currencyNames[c.row.Currency]; ok {
		return n
	}
	return c.row.Currency
}

// amount writes an amount of money of the statements in hundreds of millions of the company currency.
func (c *company) amount(s string) string {
	d, ok := number(s)
	if !ok {
		return textNoFigure
	}
	return fmt.Sprintf(fmtMoney, hundredMillions(d), c.currencyName())
}

// date writes a day as month and day, with the year when it is not the page year.
func (c *company) date(d contracts.Day) string {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return string(d)
	}
	text := fmt.Sprintf(fmtDate, int(t.Month()), t.Day())
	if !strings.HasPrefix(string(c.in.Today), fmt.Sprintf("%d-", t.Year())) {
		text = fmt.Sprintf(fmtDateYear, t.Year(), text)
	}
	return text
}

func daysBefore(day contracts.Day, n int) contracts.Day {
	t, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return day
	}
	return contracts.Day(t.AddDate(0, 0, -n).Format(time.DateOnly))
}
