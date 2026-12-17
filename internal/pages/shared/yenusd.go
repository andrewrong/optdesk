package shared

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// The dollar value beside each yen amount of a page (docs/GLOSSARY.md: a local-currency amount carries its
// dollar value). The stored figures stay in yen; only the page text gets "(≈$x)" after a yen amount.

// UsdJpyPair is the pair of the rate read for the yen amounts.
const UsdJpyPair = "USDJPY"

// yenAmountRe is one yen amount as the pages write it: the sign (ASCII or typographic minus) before the
// symbol, grouped digits and an optional fraction.
var yenAmountRe = regexp.MustCompile(`([-\x{2212}]?)\x{a5}([0-9][0-9,]*)(\.[0-9]+)?`)

// YenRate is the USDJPY rate read for a day. A zero YenRate has no rate: Annotate leaves the text as it is.
type YenRate struct {
	rate decimal.Decimal
	day  string
	ok   bool
}

// ReadYenRate reads the newest USDJPY rate on or before day. A nil reader, no rate or an unusable rate gives a
// YenRate without a rate and no error; a reader error is an error.
func ReadYenRate(ctx context.Context, fx bar.FxRateReader, day contracts.Day) (YenRate, error) {
	if fx == nil {
		return YenRate{}, nil
	}
	r, found, err := fx.LatestFxRate(ctx, UsdJpyPair, day)
	if err != nil {
		return YenRate{}, fmt.Errorf("read %s rate: %w", UsdJpyPair, err)
	}
	if !found {
		return YenRate{}, nil
	}
	rate, perr := decimal.NewFromString(r.Rate)
	if perr != nil || !rate.IsPositive() {
		return YenRate{}, nil
	}
	return YenRate{rate: rate, day: r.RateDay.Format("2006-01-02"), ok: true}, nil
}

// Found reports whether there is a rate.
func (y YenRate) Found() bool { return y.ok }

// Note is the sentence that names the rate and its day, or says the rate is missing.
func (y YenRate) Note() string {
	if !y.ok {
		return yenNoFXNote
	}
	return fmt.Sprintf(yenFXNote, UsdJpyPair, y.rate.StringFixed(2), y.day)
}

// Annotate writes "(≈$x)" after each yen amount of s; whole dollars from 100 up, two places below. Without a
// rate it returns s.
func (y YenRate) Annotate(s string) string {
	if !y.ok {
		return s
	}
	return yenAmountRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := yenAmountRe.FindStringSubmatch(m)
		yen, err := decimal.NewFromString(strings.ReplaceAll(sub[2], ",", "") + sub[3])
		if err != nil {
			return m
		}
		return m + " (≈" + sub[1] + "$" + usdText(yen.Div(y.rate)) + ")"
	})
}

// AnnotateJSON is Annotate over a page's JSON bytes.
func (y YenRate) AnnotateJSON(b []byte) []byte {
	if !y.ok {
		return b
	}
	return []byte(y.Annotate(string(b)))
}

func usdText(usd decimal.Decimal) string {
	if usd.Abs().LessThan(decimal.NewFromInt(100)) {
		return usd.StringFixed(2)
	}
	return GroupDigits(usd.Round(0).String())
}

// HasYen reports whether s holds a yen amount.
func HasYen(s string) bool { return strings.Contains(s, "¥") }
