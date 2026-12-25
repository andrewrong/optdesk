package pagefig

import (
	"math/big"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

func (holdingFigures) Risk(in blockapi.RiskIn) blockapi.RiskResult { return risk(in) }

// bucket sums one key; bad is set when a part was unreadable.
type bucket struct {
	sum *big.Rat
	bad bool
	// why is a gap reason known for the whole line (unsupported_currency); it wins over the sum.
	why string
	// cur is the currency of a Delta line ("" read as USD); mixed is set when two currencies met.
	cur   string
	seen  bool
	mixed bool
}

// setCur records the currency c of a part of the line.
func (b *bucket) setCur(c string) {
	if c == "" {
		c = "USD"
	}
	if b.seen && b.cur != c {
		b.mixed = true
	}
	b.cur, b.seen = c, true
}

// bucketFor returns the bucket of key, made when absent.
func bucketFor(m map[string]*bucket, key string) *bucket {
	b := m[key]
	if b == nil {
		b = &bucket{sum: new(big.Rat)}
		m[key] = b
	}
	return b
}

// risk sums stock quantity and option delta by underlying, option vega by expiry. Mark is never
// read. A Delta line has the currency of its name; the Delta total is one for each currency (USD, JPY). A greek
// with Currency JPY has its vega divided by in.UsdJpy; without a positive rate its vega line and the
// vega total are the gap unsupported_currency and its delta is added unchanged. An unreadable number
// makes its line and the total missing_input.
func risk(in blockapi.RiskIn) blockapi.RiskResult {
	delta, vega := map[string]*bucket{}, map[string]*bucket{}
	add := func(m map[string]*bucket, key, text string) {
		b := bucketFor(m, key)
		if r, ok := parse(text); ok {
			b.sum.Add(b.sum, r)
		} else {
			b.bad = true
		}
	}
	rate, rateOK := parse(in.UsdJpy)
	rateOK = rateOK && rate.Sign() > 0
	for _, s := range in.Stocks {
		add(delta, s.Underlying, s.Quantity)
		bucketFor(delta, s.Underlying).setCur(s.Currency)
	}
	for _, g := range in.Greeks {
		add(delta, g.Underlying, g.Delta)
		bucketFor(delta, g.Underlying).setCur(g.Currency)
		if g.Currency != instrumentclass.CurrencyJPY {
			add(vega, string(g.Expiry), g.Vega)
			continue
		}
		if !rateOK {
			bucketFor(vega, string(g.Expiry)).why = "unsupported_currency"
			continue
		}
		v, ok := parse(g.Vega)
		if !ok {
			add(vega, string(g.Expiry), g.Vega)
			continue
		}
		add(vega, string(g.Expiry), new(big.Rat).Quo(v, rate).FloatString(12))
	}
	var out blockapi.RiskResult
	out.Delta, out.DeltaTotal = lines(delta, "")
	out.Delta, out.DeltaTotals = deltaCurrencies(delta, out.Delta)
	if !rateOK {
		rate = nil
	}
	out.DollarTotals, out.DollarMissing = dollarDelta(delta, out.Delta, in.Spots, rate)
	out.Vega, out.VegaTotal = lines(vega, "")
	return out
}

// deltaCurrencies sets the currency of each Delta line (from the sorted buckets, in line order), turns an unsupported
// currency or a mixed name into its line gap, and sums one total for each of USD and JPY.
func deltaCurrencies(m map[string]*bucket, ls []blockapi.RiskLine) ([]blockapi.RiskLine, []blockapi.RiskTotal) {
	sums := map[string]*big.Rat{"USD": new(big.Rat), "JPY": new(big.Rat)}
	gaps := map[string]string{}
	counted := map[string]bool{}
	for i := range ls {
		b := m[ls[i].Key]
		switch {
		case b.mixed:
			ls[i].Value = gap("missing_input")
			continue
		case b.cur != "USD" && b.cur != "JPY":
			ls[i].Currency = b.cur
			ls[i].Value = gap("unsupported_currency")
			continue
		}
		ls[i].Currency = b.cur
		counted[b.cur] = true
		if ls[i].Value.Gap != "" {
			if gaps[b.cur] == "" {
				gaps[b.cur] = ls[i].Value.Gap
			}
			continue
		}
		sums[b.cur].Add(sums[b.cur], b.sum)
	}
	var totals []blockapi.RiskTotal
	for _, c := range []string{"USD", "JPY"} {
		if counted[c] {
			totals = append(totals, blockapi.RiskTotal{Currency: c, Value: total(sums[c], gaps[c])})
		}
	}
	return ls, totals
}

// dollarDelta sets Spot and DollarDelta on each Delta line (share Delta x spot, in the currency of the line) and sums
// them for each of USD and JPY. A line with no readable spot is the gap missing_quote, is left out of the total and is
// counted in the second result; a line that is a gap already keeps its gap. A currency with lines but no counted one
// has a gap total. With a rate (JPY per USD, nil is none) a JPY line's dollar Delta is divided by it, the line's
// Currency becomes USD and it counts in the USD total.
func dollarDelta(m map[string]*bucket, ls []blockapi.RiskLine, spots map[string]string,
	rate *big.Rat) ([]blockapi.RiskTotal, int) {
	sums := map[string]*big.Rat{"USD": new(big.Rat), "JPY": new(big.Rat)}
	counted, seen := map[string]int{}, map[string]bool{}
	gaps := map[string]string{}
	missing := 0
	for i := range ls {
		cur := ls[i].Currency
		if ls[i].Value.Gap != "" || (cur != "USD" && cur != "JPY") {
			ls[i].DollarDelta = gap(ls[i].Value.Gap)
			if cur == "USD" || cur == "JPY" {
				seen[cur] = true
				if gaps[cur] == "" {
					gaps[cur] = ls[i].Value.Gap
				}
			}
			continue
		}
		convert := cur == instrumentclass.CurrencyJPY && rate != nil
		if convert {
			cur, ls[i].Currency = instrumentclass.CurrencyUSD, instrumentclass.CurrencyUSD
		}
		seen[cur] = true
		spot, ok := parse(spots[ls[i].Key])
		if !ok {
			ls[i].DollarDelta = gap("missing_quote")
			missing++
			continue
		}
		ls[i].Spot = strings.TrimSpace(spots[ls[i].Key])
		d := new(big.Rat).Mul(m[ls[i].Key].sum, spot)
		if convert {
			d.Quo(d, rate)
		}
		ls[i].DollarDelta = total(d, "")
		sums[cur].Add(sums[cur], d)
		counted[cur]++
	}
	var totals []blockapi.RiskTotal
	for _, c := range []string{"USD", "JPY"} {
		switch {
		case !seen[c]:
		case gaps[c] != "":
			totals = append(totals, blockapi.RiskTotal{Currency: c, Value: gap(gaps[c])})
		case counted[c] == 0:
			totals = append(totals, blockapi.RiskTotal{Currency: c, Value: gap("missing_quote")})
		default:
			totals = append(totals, blockapi.RiskTotal{Currency: c, Value: total(sums[c], "")})
		}
	}
	return totals, missing
}

// lines turns buckets into lines sorted by key and a total; g is a gap already known for it.
func lines(m map[string]*bucket, g string) ([]blockapi.RiskLine, compute.FigureValue) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, strings.Compare)
	var out []blockapi.RiskLine
	sum := new(big.Rat)
	for _, k := range keys {
		b := m[k]
		if b.why != "" {
			out = append(out, blockapi.RiskLine{Key: k, Value: gap(b.why)})
			if g == "" {
				g = b.why
			}
			continue
		}
		if b.bad {
			out = append(out, blockapi.RiskLine{Key: k, Value: gap("missing_input")})
			if g == "" {
				g = "missing_input"
			}
			continue
		}
		out = append(out, blockapi.RiskLine{Key: k, Value: total(b.sum, "")})
		sum.Add(sum, b.sum)
	}
	return out, total(sum, g)
}
