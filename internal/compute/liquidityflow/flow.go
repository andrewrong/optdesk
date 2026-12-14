// Package liquidityflow splits the weekly change of reserves by the H.4.1 identity:
// change of reserves = change of assets - change of TGA - change of the foreign repo pool
// - change of the other reverse repo - change of currency + residual. Whole USD, integer
// arithmetic, so the terms add up exactly.
package liquidityflow

import "github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"

type api = liquidityflowapi.Observation

// Explain splits the change of reserves between two adjacent Wednesdays.
func Explain(in liquidityflowapi.Input) liquidityflowapi.Result {
	if !adjacentWednesdays(in.Prev, in.Cur) {
		return unavailable("not_adjacent_wednesdays", nil)
	}
	if g := gaps(in); len(g) > 0 {
		return unavailable("input_gap", g)
	}
	r := liquidityflowapi.Result{FormulaVersion: liquidityflowapi.FormulaVersion, Available: true}
	p, c := in.PrevWeek, in.CurWeek
	r.ReserveChange = c[liquidityflowapi.WRBWFRBL].Value - p[liquidityflowapi.WRBWFRBL].Value
	var sum int64
	add := func(name, series string, sign int, prev, cur api) {
		tm := liquidityflowapi.Term{Name: name, Series: series, Sign: sign, Prev: prev, Cur: cur,
			Contribution: int64(sign) * (cur.Value - prev.Value)}
		sum += tm.Contribution
		r.Terms = append(r.Terms, tm)
	}
	add("美联储资产", liquidityflowapi.WALCL, 1, p[liquidityflowapi.WALCL], c[liquidityflowapi.WALCL])
	add("财政部TGA", liquidityflowapi.WDTGAL, -1, p[liquidityflowapi.WDTGAL], c[liquidityflowapi.WDTGAL])
	add("外国回购池", liquidityflowapi.WLRRAFOIAL, -1, p[liquidityflowapi.WLRRAFOIAL], c[liquidityflowapi.WLRRAFOIAL])
	other := func(w liquidityflowapi.Week) api {
		o := w[liquidityflowapi.WLRRAL]
		o.Value -= w[liquidityflowapi.WLRRAFOIAL].Value
		return o
	}
	add("其余逆回购", "WLRRAL-WLRRAFOIAL", -1, other(p), other(c))
	add("流通现金", liquidityflowapi.WLFN, -1, p[liquidityflowapi.WLFN], c[liquidityflowapi.WLFN])
	r.Residual = r.ReserveChange - sum
	r.Terms = append(r.Terms, liquidityflowapi.Term{Name: "残差", Series: "residual", Sign: 1, Contribution: r.Residual})
	r.MaxResidualRatio = ratio(in)
	r.Reliable = float64(abs(r.Residual)) <= r.MaxResidualRatio*float64(abs(r.ReserveChange))
	r.Levels = levels(in)
	r.Sentence = sentence(r)
	return r
}

func ratio(in liquidityflowapi.Input) float64 {
	if in.MaxResidualRatio > 0 {
		return in.MaxResidualRatio
	}
	return liquidityflowapi.DefaultMaxResidualRatio
}

// levels are the balances beside the split; a missing level-only series blanks its own line only.
func levels(in liquidityflowapi.Input) liquidityflowapi.Levels {
	l := liquidityflowapi.Levels{Reserves: in.CurWeek[liquidityflowapi.WRBWFRBL]}
	l.ONRRP, l.ONRRPOK = in.Levels[liquidityflowapi.RRPONTSYD]
	l.BankAssets, l.BankAssetsOK = in.Levels[liquidityflowapi.TLAACBW027SBOG]
	if l.BankAssetsOK && l.BankAssets.Value > 0 {
		l.ReservesOverAssets = 100 * float64(l.Reserves.Value) / float64(l.BankAssets.Value)
		l.ReservesOverAssetsOK = true
	}
	return l
}
