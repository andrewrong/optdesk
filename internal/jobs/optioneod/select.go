package optioneod

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

// spotStrikesPerSide is how many strikes below the spot, and how many at or above it, an entry with a BuyPrice keeps
// on top of its range.
const spotStrikesPerSide = 2

type strikeValue struct {
	text  string
	value float64
}

// selectContracts picks the pairs to collect from one chain. With max_dte set the expirations are those with DTE
// in min_dte..max_dte, and a symbol with a BuyPrice takes its strikes from rangeStrikes (watch.go)
// and, per expiry, the two strikes below and the two at or above the spot (strike_band applies). Otherwise: the nearest
// maxExpiries expirations on or after
// day (YYYY-MM-DD), and of the strikes those inside price*(1-band) to price*(1+band), at most perSide below the
// price and at most perSide at or above it, nearest first; both rights. Strikes compare by value and are sent on as
// the text the chain gave. The result is ordered by expiry, strike and right (C before P).
func selectContracts(chain broker.Chain, u underlying, day string, price float64, m manifest) []broker.Contract {
	d := strings.ReplaceAll(day, "-", "")
	var expiries []string
	if m.MaxDTE > 0 {
		expiries = withBracket(dteExpiries(chain.Expirations, d, m.MinDTE, m.MaxDTE), chain.Expirations, d)
	} else {
		expiries = nearestExpiries(chain.Expirations, d, m.MaxExpiries)
	}
	// With strike_band_below or strike_band_above set the window is price*(1-below) to price*(1+above), an unset
	// one falling back to strike_band, and every listed strike inside it is taken (no cap per side).
	wide := m.StrikeBandBelow != 0 || m.StrikeBandAbove != 0
	lo, hi, perSide := price*(1-m.StrikeBand), price*(1+m.StrikeBand), m.MaxStrikesPerSide
	if wide {
		below, above := m.StrikeBandBelow, m.StrikeBandAbove
		if below == 0 {
			below = m.StrikeBand
		}
		if above == 0 {
			above = m.StrikeBand
		}
		lo, hi, perSide = price*(1-below), price*(1+above), 0
	}
	var strikes []strikeValue
	if bp := m.buy[u.Symbol]; bp != "" && m.BuyLow != "" {
		limit := m.MaxStrikes
		if limit == 0 {
			limit = defaultMaxStrikes
		}
		near := spotStrikesPerSide
		if wide {
			near = 0
		}
		strikes = mergeStrikes(rangeStrikes(chain.Strikes, bp, m.BuyLow, m.BuyHigh, price, limit),
			nearestStrikes(chain.Strikes, price, lo, hi, near))
	} else {
		strikes = nearestStrikes(chain.Strikes, price, lo, hi, perSide)
	}
	out := make([]broker.Contract, 0, len(expiries)*len(strikes)*2)
	for _, e := range expiries {
		for _, s := range strikes {
			for _, right := range []string{"C", "P"} {
				out = append(out, broker.Contract{
					SecType: secOf(instrumentclass.KindOption), Symbol: u.Symbol, Exchange: chain.Exchange, Currency: u.Currency,
					Expiry: e, Strike: s.text, Right: right, Multiplier: chain.Multiplier, TradingClass: chain.TradingClass,
				})
			}
		}
	}
	return out
}

// mergeStrikes joins two strike lists without a strike twice (by value), ordered by value.
func mergeStrikes(a, b []strikeValue) []strikeValue {
	seen := make(map[float64]bool, len(a)+len(b))
	out := make([]strikeValue, 0, len(a)+len(b))
	for _, s := range append(append([]strikeValue{}, a...), b...) {
		if !seen[s.value] {
			seen[s.value] = true
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].value < out[j].value })
	return out
}

func nearestExpiries(all []string, day string, n int) []string {
	var keep []string
	for _, e := range all {
		if e >= day {
			keep = append(keep, e)
		}
	}
	sort.Strings(keep)
	if len(keep) > n {
		keep = keep[:n]
	}
	return keep
}

// nearestStrikes takes the strikes in lo..hi, at most perSide below the price and perSide at or above it (0 = no cap).
func nearestStrikes(all []string, price, lo, hi float64, perSide int) []strikeValue {
	var below, above []strikeValue
	for _, t := range all {
		v, err := strconv.ParseFloat(t, 64)
		if err != nil || v < lo || v > hi {
			continue
		}
		if v < price {
			below = append(below, strikeValue{t, v})
		} else {
			above = append(above, strikeValue{t, v})
		}
	}
	sort.Slice(below, func(i, j int) bool { return below[i].value > below[j].value })
	sort.Slice(above, func(i, j int) bool { return above[i].value < above[j].value })
	if perSide > 0 && len(below) > perSide {
		below = below[:perSide]
	}
	if perSide > 0 && len(above) > perSide {
		above = above[:perSide]
	}
	out := slices.Concat(below, above)
	sort.Slice(out, func(i, j int) bool { return out[i].value < out[j].value })
	return out
}

// bracketDays is the horizon the stock selection must bracket with listed expiries (market.iv30_own needs 30 calendar days).
const bracketDays = 30

// bracketExpiries returns the nearest listed expiry at or below bracketDays days from day (YYYYMMDD) and the nearest at
// or above it; an empty text is a side with no listed expiry. An expiry before day is not listed.
func bracketExpiries(all []string, day string) (below, above string) {
	d, err := time.Parse("20060102", day)
	if err != nil {
		return "", ""
	}
	for _, e := range all {
		t, err := time.Parse("20060102", e)
		if err != nil || t.Before(d) {
			continue
		}
		dte := int(t.Sub(d).Hours() / 24)
		if dte <= bracketDays && (below == "" || e > below) {
			below = e
		}
		if dte >= bracketDays && (above == "" || e < above) {
			above = e
		}
	}
	return below, above
}

// withBracket adds the bracket expiries of all to keep, sorted and without a repeat.
func withBracket(keep, all []string, day string) []string {
	below, above := bracketExpiries(all, day)
	for _, e := range []string{below, above} {
		if e != "" && !slices.Contains(keep, e) {
			keep = append(keep, e)
		}
	}
	sort.Strings(keep)
	return keep
}

// bracketGaps names each side of bracketDays days that has no listed expiry, as reason text.
func bracketGaps(all []string, day string) []string {
	below, above := bracketExpiries(all, day)
	var out []string
	if below == "" {
		out = append(out, fmt.Sprintf("no listed expiry at or below %d days", bracketDays))
	}
	if above == "" {
		out = append(out, fmt.Sprintf("no listed expiry at or above %d days", bracketDays))
	}
	return out
}
