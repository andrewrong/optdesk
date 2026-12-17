package optionresult

import (
	"math/big"
	"sort"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/optionresultapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

type reviewer struct{}

// NewReview returns the review rule: exact (math/big.Rat), pure, no clock and no I/O.
func NewReview() optionresultapi.Reviewer { return reviewer{} }

type underKey struct{ under, currency string }

// Summarise reviews the closed positions (the same rows as Summarise of the sections): the result by
// underlying and currency, the win rate, the trades closed in the last TradeDays days (newest first) and the
// comparison of the early closes with holding to expiry.
func (reviewer) Summarise(in optionresultapi.Input) optionresultapi.Review {
	var rows []row
	for _, p := range in.Positions {
		if r, ok := parseRow(p); ok {
			rows = append(rows, r)
		}
	}
	out := optionresultapi.Review{ByUnderlying: byUnderlying(rows), WinRate: winRate(rows), Trades: recent(rows, in.AsOf)}
	out.EarlyVsHold = earlyVsHold(rows, in)
	return out
}

func byUnderlying(rows []row) []optionresultapi.UnderlyingRow {
	type acc struct {
		n                 int
		premium, realized *big.Rat
	}
	m := map[underKey]*acc{}
	for _, r := range rows {
		k := underKey{r.pos.Underlying, r.pos.Currency}
		a := m[k]
		if a == nil {
			a = &acc{premium: new(big.Rat), realized: new(big.Rat)}
			m[k] = a
		}
		a.n++
		a.premium.Add(a.premium, r.premium)
		a.realized.Add(a.realized, r.realized)
	}
	out := make([]optionresultapi.UnderlyingRow, 0, len(m))
	for k, a := range m {
		out = append(out, optionresultapi.UnderlyingRow{Underlying: k.under, Currency: k.currency, Count: a.n,
			Premium: fixed(a.premium, 4), Realized: fixed(a.realized, 4)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Underlying != out[j].Underlying {
			return out[i].Underlying < out[j].Underlying
		}
		return out[i].Currency < out[j].Currency
	})
	return out
}

func winRate(rows []row) optionresultapi.WinRate {
	w := optionresultapi.WinRate{Closed: len(rows), Small: len(rows) < optionresultapi.SmallSample}
	for _, r := range rows {
		if r.realized.Sign() > 0 {
			w.Wins++
		}
	}
	if w.Closed > 0 {
		w.Rate = fixed(big.NewRat(int64(w.Wins), int64(w.Closed)), 6)
	}
	return w
}

// recent lists the positions closed on or after AsOf minus TradeDays, newest close first.
func recent(rows []row, asOf contracts.Day) []optionresultapi.Trade {
	end, err := time.Parse(time.DateOnly, string(asOf))
	if err != nil {
		return nil
	}
	from := contracts.Day(end.AddDate(0, 0, -optionresultapi.TradeDays).Format(time.DateOnly))
	var picked []row
	for _, r := range rows {
		if r.pos.ClosedOn >= from {
			picked = append(picked, r)
		}
	}
	sort.SliceStable(picked, func(i, j int) bool { return picked[i].pos.ClosedOn > picked[j].pos.ClosedOn })
	var out []optionresultapi.Trade
	for _, r := range picked {
		p := r.pos
		out = append(out, optionresultapi.Trade{Underlying: p.Underlying, Right: p.Right, Strike: p.Strike, Expiry: p.Expiry,
			OpenedOn: p.OpenedOn, ClosedOn: p.ClosedOn, Ending: p.Status, Currency: p.Currency,
			Premium: fixed(r.premium, 4), Realized: fixed(r.realized, 4)})
	}
	return out
}

// earlyVsHold compares every sold option that was closed (Status closed) before an expiry that is before
// AsOf with holding it: hold = premium - intrinsic value at the close of the underlying on the expiry day.
func earlyVsHold(rows []row, in optionresultapi.Input) optionresultapi.EarlyVsHold {
	var list []row
	for _, r := range rows {
		p := r.pos
		if r.sold && p.Status == "closed" && p.Expiry != "" && p.ClosedOn < contracts.Day(p.Expiry) && contracts.Day(p.Expiry) < in.AsOf {
			list = append(list, r)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i].pos, list[j].pos
		if a.Underlying != b.Underlying {
			return a.Underlying < b.Underlying
		}
		return a.Expiry < b.Expiry
	})
	var out optionresultapi.EarlyVsHold
	sums := map[string]*big.Rat{}
	counts := map[string]int{}
	for _, r := range list {
		t, diff := earlyTrade(r, in.Closes)
		out.Trades = append(out.Trades, t)
		if t.Gap {
			out.Gaps++
			continue
		}
		c := r.pos.Currency
		if sums[c] == nil {
			sums[c] = new(big.Rat)
		}
		sums[c].Add(sums[c], diff)
		counts[c]++
	}
	for c, s := range sums {
		out.Totals = append(out.Totals, optionresultapi.EarlyTotal{Currency: c, Count: counts[c], Diff: fixed(s, 4)})
	}
	sort.Slice(out.Totals, func(i, j int) bool { return out.Totals[i].Currency < out.Totals[j].Currency })
	return out
}

// earlyTrade is the comparison of one position and its Diff; a missing or unreadable close is a gap.
func earlyTrade(r row, closes map[optionresultapi.CloseKey]string) (optionresultapi.EarlyTrade, *big.Rat) {
	p := r.pos
	t := optionresultapi.EarlyTrade{Underlying: p.Underlying, Right: p.Right, Strike: p.Strike, Expiry: p.Expiry,
		ClosedOn: p.ClosedOn, Currency: p.Currency, Realized: fixed(r.realized, 4), Gap: true}
	text, ok := closes[optionresultapi.CloseKey{Underlying: p.Underlying, Day: contracts.Day(p.Expiry)}]
	spot, okSpot := parse(text)
	strike, okStrike := parse(p.Strike)
	if !ok || !okSpot || !okStrike {
		return t, nil
	}
	intrinsic := new(big.Rat)
	switch p.Right {
	case "P":
		intrinsic.Sub(strike, spot)
	case "C":
		intrinsic.Sub(spot, strike)
	default:
		return t, nil
	}
	if intrinsic.Sign() < 0 {
		intrinsic.SetInt64(0)
	}
	intrinsic.Mul(intrinsic, shares(p))
	hold := new(big.Rat).Sub(r.premium, intrinsic)
	diff := new(big.Rat).Sub(r.realized, hold)
	t.Gap, t.Close = false, text
	t.Intrinsic, t.Hold, t.Diff = fixed(intrinsic, 4), fixed(hold, 4), fixed(diff, 4)
	return t, diff
}
