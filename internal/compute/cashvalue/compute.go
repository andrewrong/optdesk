// Package cashvalue values a company from its last four quarters of free cash flow and finds
// the growth its price implies. Pure: exact decimals, no clock, no I/O.
package cashvalue

import (
	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
)

var _ cashvalueapi.ComputeFunc = Compute

const (
	window = 4  // quarters of one year
	back   = 12 // quarters between the two revenue years
)

// settings are Params as numbers.
type settings struct {
	rate, lower, higher, terminal, min, max, lowStep, floor, highStep, searchLow, searchHigh, jump decimal.Decimal
}

func parse(p cashvalueapi.Params) (s settings, ok bool) {
	ok = true
	num := func(text string) decimal.Decimal {
		d, err := decimal.NewFromString(text)
		ok = ok && err == nil
		return d
	}
	s = settings{
		rate: num(p.DiscountRate), lower: num(p.LowerRate), higher: num(p.HigherRate),
		terminal: num(p.TerminalGrowth), min: num(p.NeutralMin), max: num(p.NeutralMax),
		lowStep: num(p.LowStep), floor: num(p.LowFloor), highStep: num(p.HighStep),
		searchLow: num(p.SearchLow), searchHigh: num(p.SearchHigh), jump: num(p.ShareJump),
	}
	ok = ok && p.Years > 1 && p.MinQuarters >= back+window &&
		s.rate.GreaterThan(s.terminal) && s.lower.GreaterThan(s.terminal) && s.higher.GreaterThan(s.terminal)
	return s, ok
}

// Compute implements cashvalueapi.ComputeFunc.
func Compute(in cashvalueapi.Input) cashvalueapi.Result {
	p := in.Params
	if p == (cashvalueapi.Params{}) {
		p = DefaultParams()
	}
	s, ok := parse(p)
	if !ok {
		return refuse(cashvalueapi.ReasonBadParams, "")
	}
	in.Params = p
	f, reason, detail := read(in, s)
	if reason != "" {
		return refuse(reason, detail)
	}
	m := model{freeCash: f.freeCash, shares: f.shares, terminal: s.terminal, years: p.Years}

	g := neutralGrowth(f.recent.DivRound(f.old, places), s)
	tier := func(growth decimal.Decimal) cashvalueapi.Tier {
		return cashvalueapi.Tier{Growth: growth.StringFixed(4), Value: m.value(growth, s.rate).StringFixed(2)}
	}
	res := cashvalueapi.Result{
		State:        cashvalueapi.StateOK,
		Conservative: tier(decimal.Max(g.Sub(s.lowStep), s.floor)),
		Neutral:      tier(g),
		Optimistic:   tier(g.Add(s.highStep)),

		NeutralAtLowerRate:  m.value(g, s.lower).StringFixed(2),
		NeutralAtHigherRate: m.value(g, s.higher).StringFixed(2),
		FreeCash:            f.freeCash.String(),
		Shares:              f.shares.String(),
	}
	for _, q := range in.Quarters[:window] {
		res.Quarters = append(res.Quarters, q.Label)
	}
	at := func(growth decimal.Decimal) decimal.Decimal { return m.value(growth, s.rate) }
	switch {
	case f.price.GreaterThan(at(s.searchHigh)):
		res.ImpliedState = cashvalueapi.StateAbove
	case f.price.LessThan(at(s.searchLow)):
		res.ImpliedState = cashvalueapi.StateBelow
	default:
		res.ImpliedState = cashvalueapi.StateOK
		res.ImpliedGrowth = bisect(s.searchLow, s.searchHigh, f.price, at).StringFixed(4)
	}
	return res
}

// neutralGrowth is the yearly growth whose cube is ratio (this year's revenue over that of
// three years before), within its bounds.
func neutralGrowth(ratio decimal.Decimal, s settings) decimal.Decimal {
	cube := func(g decimal.Decimal) decimal.Decimal {
		x := one.Add(g)
		return x.Mul(x).Mul(x).Round(places)
	}
	switch {
	case !ratio.GreaterThan(cube(s.min)):
		return s.min
	case !ratio.LessThan(cube(s.max)):
		return s.max
	}
	return bisect(s.min, s.max, ratio, cube)
}

func refuse(reason, detail string) cashvalueapi.Result {
	return cashvalueapi.Result{State: cashvalueapi.StateNoValue, Reason: reason, Detail: detail}
}

func number(c companydataapi.Cell) (decimal.Decimal, bool) {
	if c.Missing {
		return decimal.Zero, false
	}
	d, err := decimal.NewFromString(c.Value)
	return d, err == nil
}

// sum adds one column; on a missing cell it returns false.
func sum(qs []companydataapi.Quarter, col func(companydataapi.Quarter) companydataapi.Cell) (decimal.Decimal, bool) {
	total := decimal.Zero
	for _, q := range qs {
		v, ok := number(col(q))
		if !ok {
			return decimal.Zero, false
		}
		total = total.Add(v)
	}
	return total, true
}
