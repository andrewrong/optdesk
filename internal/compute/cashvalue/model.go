package cashvalue

import "github.com/shopspring/decimal"

// places is the precision kept in every product and quotient.
const places = 20

// halvings narrows any search range of this package to far below the printed precision.
const halvings = 40

var one = decimal.NewFromInt(1)

// model is the discounted cash flow of one company, without its first year growth and rate.
type model struct {
	freeCash, shares, terminal decimal.Decimal
	years                      int
}

// value is the value per share: growth falls in a straight line from g in year 1 to the
// terminal growth in the last year, flows are discounted at each year end.
func (m model) value(g, rate decimal.Decimal) decimal.Decimal {
	flow, discount, sum := m.freeCash, one, decimal.Zero
	steps := decimal.NewFromInt(int64(m.years - 1))
	for y := range m.years {
		growth := g.Add(m.terminal.Sub(g).Mul(decimal.NewFromInt(int64(y))).DivRound(steps, places))
		flow = flow.Mul(one.Add(growth)).Round(places)
		discount = discount.Mul(one.Add(rate)).Round(places)
		sum = sum.Add(flow.DivRound(discount, places))
	}
	last := flow.Mul(one.Add(m.terminal)).DivRound(rate.Sub(m.terminal), places)
	return sum.Add(last.DivRound(discount, places)).DivRound(m.shares, places)
}

// bisect finds x in [lo, hi] where the increasing f reaches target.
func bisect(lo, hi, target decimal.Decimal, f func(decimal.Decimal) decimal.Decimal) decimal.Decimal {
	two := decimal.NewFromInt(2)
	for range halvings {
		mid := lo.Add(hi).DivRound(two, places)
		if f(mid).LessThan(target) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo.Add(hi).DivRound(two, places)
}
