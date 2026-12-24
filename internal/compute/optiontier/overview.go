package optiontier

import (
	"cmp"
	"slices"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
)

// writeOverview fills the orders of b over all rows of a company: inRange has the shown rows and those
// folded only over the cap, outRange every other row.
func writeOverview(b *optiontierapi.CompanyBlock, inRange, outRange []*rowState) {
	sortByYield(inRange)
	sortByYield(outRange)
	b.InRange, b.OutRange = keysOf(inRange), keysOf(outRange)
	if len(inRange) > 0 {
		b.BestInRange = inRange[0].v.YieldPct
	}
	b.SpotVsBuyPct = spotVsBuy(inRange, outRange)
	b.ByMargin = orderBy(inRange, outRange, func(v optiontierapi.Verdict) string { return v.MarginPct })
	b.ByBelowSpot = orderBy(inRange, outRange, func(v optiontierapi.Verdict) string { return v.BelowSpotPct })
}

// writeFlags marks a row whose break-even is below its buy price and one whose company reports earnings not after
// its expiry. It needs the figures of v.
func writeFlags(v *optiontierapi.Verdict, r optiontierapi.Row) {
	be, okBE := parse(v.BreakEven)
	buy, okBuy := parse(r.BuyPrice)
	v.UnderBuy = okBE && okBuy && buy.IsPositive() && be.LessThan(buy)
	v.EarningsBeforeExpiry = r.NextEarnings != "" && r.NextEarnings <= r.Expiry
}

// orderBy is the keys of inRange then outRange, each part by figure descending (empty last), then DTE, strike
// and key ascending.
func orderBy(inRange, outRange []*rowState, figure func(optiontierapi.Verdict) string) []string {
	out := []string{}
	for _, part := range [][]*rowState{inRange, outRange} {
		sorted := slices.Clone(part)
		slices.SortStableFunc(sorted, func(a, b *rowState) int {
			return cmp.Or(
				descText(figure(a.v), figure(b.v)),
				cmp.Compare(a.row.DTE, b.row.DTE),
				strikeCmp(a.row.Strike, b.row.Strike),
				cmp.Compare(a.row.Key, b.row.Key),
			)
		})
		out = append(out, keysOf(sorted)...)
	}
	return out
}

// spotVsBuy is how far the spot is above the buy price in percent of the buy price, negative below, from the
// first row (in range first) that has both; "" when none has.
func spotVsBuy(parts ...[]*rowState) string {
	for _, rows := range parts {
		for _, s := range rows {
			spot, okSpot := parse(s.row.Spot)
			buy, okBuy := parse(s.row.BuyPrice)
			if okSpot && okBuy && spot.IsPositive() && buy.IsPositive() {
				return pct(spot.Sub(buy).Mul(hundred).DivRound(buy, yieldScale))
			}
		}
	}
	return ""
}

// keysOf is the keys of rows in their order, never nil.
func keysOf(rows []*rowState) []string {
	out := make([]string, len(rows))
	for i, s := range rows {
		out[i] = s.row.Key
	}
	return out
}
