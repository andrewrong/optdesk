// Package fxpairs holds the configured FX pair list and the pure day-based
// staleness rule for FX rates.
package fxpairs

import (
	"fmt"
	"regexp"
	"time"
	_ "time/tzdata" // the staleness rule needs America/New_York even on bare hosts

	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

// Pair is one FX pair: base currency priced in quote currency (USDJPY: USD in JPY).
type Pair struct {
	Pair     string `toml:"pair"`     // six letters, e.g. USDJPY
	Base     string `toml:"base"`     // e.g. USD
	Quote    string `toml:"quote"`    // e.g. JPY
	SecType  string `toml:"sec_type"` // IBKR contract fields
	Symbol   string `toml:"symbol"`
	Exchange string `toml:"exchange"`
	Currency string `toml:"currency"`
	Intraday bool   `toml:"intraday"` // refreshed by the intraday job
}

var pairRe = regexp.MustCompile(`^[A-Z]{6}$`)

// Default returns the default list (the only place a pair is spelled in code).
func Default() []Pair {
	cls, err := instrumentclass.Classify(instrumentclass.Input{Kind: string(instrumentclass.KindFX), Currency: "JPY", Symbol: "USD"})
	if err != nil {
		panic(err) // fx is fx by kind alone, so this cannot happen
	}
	return []Pair{{
		Pair: "USDJPY", Base: "USD", Quote: "JPY",
		SecType: cls.SecType, Symbol: "USD", Exchange: cls.Exchange, Currency: "JPY",
		Intraday: true,
	}}
}

// Validate checks every entry and rejects duplicates.
func Validate(list []Pair) error {
	seen := map[string]bool{}
	for _, p := range list {
		if !pairRe.MatchString(p.Pair) {
			return fmt.Errorf("fx pair %q: want six upper-case letters", p.Pair)
		}
		if p.Base+p.Quote != p.Pair {
			return fmt.Errorf("fx pair %s: base %q + quote %q mismatch", p.Pair, p.Base, p.Quote)
		}
		if p.SecType == "" || p.Symbol == "" || p.Exchange == "" || p.Currency == "" {
			return fmt.Errorf("fx pair %s: incomplete contract fields", p.Pair)
		}
		if seen[p.Pair] {
			return fmt.Errorf("fx pair %s: duplicate", p.Pair)
		}
		seen[p.Pair] = true
	}
	return nil
}

// ForCurrency returns the pair that converts the given non-USD currency to
// USD (USD base, currency as quote). ok is false when the list has none, which
// callers show as a gap.
func ForCurrency(list []Pair, currency string) (Pair, bool) {
	for _, p := range list {
		if p.Base == "USD" && p.Quote == currency {
			return p, true
		}
	}
	return Pair{}, false
}

// Intraday returns the pairs flagged for intraday refresh.
func Intraday(list []Pair) []Pair {
	var out []Pair
	for _, p := range list {
		if p.Intraday {
			out = append(out, p)
		}
	}
	return out
}

// LatestFxTradeDay is the most recent FX trading day (US Eastern calendar
// date, Mon-Fri) as of now. FX opens Sunday 17:00 ET and closes Friday 17:00
// ET; Saturday, Sunday and Monday before the New York cash open (09:30 ET)
// still count Friday as latest. US holidays are not exceptions.
func LatestFxTradeDay(now time.Time) (time.Time, error) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return time.Time{}, fmt.Errorf("load America/New_York: %w", err)
	}
	et := now.In(loc)
	day := time.Date(et.Year(), et.Month(), et.Day(), 0, 0, 0, 0, time.UTC)
	back := 0
	switch et.Weekday() {
	case time.Saturday:
		back = 1
	case time.Sunday:
		back = 2
	case time.Monday:
		if et.Hour() < 9 || (et.Hour() == 9 && et.Minute() < 30) {
			back = 3
		}
	case time.Tuesday, time.Wednesday, time.Thursday, time.Friday:
		// the weekday itself is the latest FX trading day
	}
	return day.AddDate(0, 0, -back), nil
}

// FxStaleDay reports whether a rate dated rateDay (calendar date, only its
// Y-M-D is used) is a gap at now: its date is before the latest FX trading
// day. If the calendar cannot be loaded the rate is reported stale.
func FxStaleDay(rateDay, now time.Time) bool {
	latest, err := LatestFxTradeDay(now)
	if err != nil {
		return true
	}
	d := time.Date(rateDay.Year(), rateDay.Month(), rateDay.Day(), 0, 0, 0, 0, time.UTC)
	return d.Before(latest)
}

// PairFor returns the pair name that converts currency to USD in the default
// list; ok is false when the list has none (callers show a gap).
func PairFor(currency string) (string, bool) {
	p, ok := ForCurrency(Default(), currency)
	return p.Pair, ok
}
