package pagefig

import (
	"math/big"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
)

// optionTiles is the pure implementation of blockapi.OptionTiles.
type optionTiles struct{}

var _ blockapi.OptionTiles = optionTiles{}

// NewOptionTiles constructs the option max loss figure (own implementation of the sums: they need exact
// big.Rat arithmetic and the two roundings of Decision 7, which no library gives). The currency factor comes
// from the shared option income definition; this package decides no currency and no opening day.
func NewOptionTiles() blockapi.OptionTiles { return optionTiles{} }

// Tiles evaluates the max loss over the open structures, a lone bought option (in.LoneBuys) left out.
func (optionTiles) Tiles(in blockapi.OptionTilesIn) blockapi.OptionTilesOut {
	var out blockapi.OptionTilesOut
	loss := new(big.Rat)
	numbered := 0
	for _, s := range in.Structures {
		if in.LoneBuys[s.ID] {
			continue
		}
		out.OpenCount++
		f, ok := parse(in.Factor[s.Currency])
		if !ok || f.Sign() <= 0 {
			out.OtherCurrency++
			continue
		}
		if _, _, ok := legPremium(s.Legs); !ok {
			out.Unreadable++
			continue
		}
		switch v, ok := parse(s.Figures.MaxLoss.Value); {
		case s.Kind == "covered_call":
			out.Covered++ // shown as "covered, not counted", in no total
		case s.Kind == "naked_call":
			out.Uncovered++
			out.MaxLossGap = "no_data"
		case ok && s.Figures.MaxLoss.Gap == "":
			loss.Add(loss, v.Mul(v, f))
			numbered++
		default:
			out.Unnumbered++
		}
	}
	if out.OpenCount > 0 && out.OtherCurrency == out.OpenCount {
		out.MaxLossGap = "unsupported_currency"
		return out
	}
	if out.Uncovered == 0 || numbered > 0 {
		out.MaxLossUsd = usdText(new(big.Rat).Abs(loss))
	}
	return out
}

// legPremium sums -Quantity x OpenPrice x Multiplier; short reports a leg of negative quantity; ok is
// false when a leg does not parse.
func legPremium(legs []compute.StructureLeg) (sum *big.Rat, short, ok bool) {
	sum = new(big.Rat)
	for _, l := range legs {
		q, okq := parse(l.Quantity)
		pr, okp := parse(l.OpenPrice)
		m, okm := parse(l.Multiplier)
		if !okq || !okp || !okm {
			return nil, false, false
		}
		if q.Sign() < 0 {
			short = true
		}
		t := new(big.Rat).Mul(q, pr)
		t.Mul(t, m)
		sum.Sub(sum, t)
	}
	return sum, short, true
}

// usdText rounds one non-negative exact sum: cents half away from zero, dollars half up.
func usdText(r *big.Rat) blockapi.UsdText {
	return blockapi.UsdText{Value: fixed(roundHalf(new(big.Rat).Mul(r, big.NewRat(100, 1))), 2), Dollars: roundHalf(r).String()}
}

// roundHalf rounds a non-negative rational half up (which is half away from zero for it).
func roundHalf(r *big.Rat) *big.Int {
	n := new(big.Int).Lsh(r.Num(), 1)
	n.Add(n, r.Denom())
	return n.Div(n, new(big.Int).Lsh(r.Denom(), 1))
}

// fixed writes an integer count of 10^-places as decimal text.
func fixed(n *big.Int, places int) string {
	s := n.String()
	for len(s) <= places {
		s = "0" + s
	}
	return s[:len(s)-places] + "." + s[len(s)-places:]
}
