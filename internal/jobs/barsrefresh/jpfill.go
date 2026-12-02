package barsrefresh

import (
	"context"
	"sort"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// jpFillDays is the window of the IB pull that fills a missing JPY day: the target day and the days before
// it that are compared with the stored yfinance closes.
const jpFillDays = 7

// fillFromIbkr fills the missing run day of a JPY stock from IB (docs/design/data-completeness.md). It pulls a
// short trades window ending at the run day and checks that every pulled day that yfinance also holds has the
// same close within restate_tolerance: IB and yfinance then use one adjustment basis. Without such an overlap, or
// with a differing close, nothing is written and the reason is the Retryable error, so the day stays a gap with
// that reason. Only the trades row of the run day is written, source ibkr, which replaces a yfinance row by
// the store rule; no adjusted_last row is taken from IB.
func (r *runState) fillFromIbkr(ctx context.Context, key string, id int64, c broker.Contract, have []contracts.PriceBar) contracts.TypedError {
	bars, err := r.pull(ctx, c, jpFillDays)
	if err != nil {
		return asTyped(err, contracts.Retryable)
	}
	var target *broker.Bar
	for i := range bars {
		if bars[i].Day == string(r.day) {
			target = &bars[i]
		}
	}
	if target == nil {
		return r.fillGap(key, "ibkr has no bar of the day")
	}
	overlap, differ := r.compareBasis(bars, have)
	if differ != "" {
		return r.fillGap(key, "adjustment basis differs from yfinance on "+differ+"; ibkr bar not written")
	}
	if overlap == 0 {
		return r.fillGap(key, "no day in common with yfinance to check the adjustment basis; ibkr bar not written")
	}
	rows, terr := r.rows([]broker.Bar{*target}, false, id, c.Currency)
	if terr != nil {
		return terr
	}
	if terr := r.upsert(ctx, rows); terr != nil {
		return terr
	}
	r.j.log.Info("bars_refresh JPY day filled from ibkr", "key", key, "day", string(r.day))
	return nil
}

func (r *runState) fillGap(key, reason string) contracts.TypedError {
	r.j.log.Warn("bars_refresh JPY ibkr fill left as a gap", "key", key, "day", string(r.day), "reason", reason)
	return newErr(contracts.Retryable, "ibkr fill: %s", reason)
}

// compareBasis counts the days before the run day that IB and the yfinance trades rows of have both hold, and
// returns the first of them (in day order) whose closes differ by more than the tolerance, or "".
func (r *runState) compareBasis(bars []broker.Bar, have []contracts.PriceBar) (overlap int, differing string) {
	yf := map[string]string{}
	for _, h := range have {
		if h.Basis == basisTrades && string(h.Source) == sourceYfinance {
			yf[h.SessionDay.Format(dayLayout)] = h.Close
		}
	}
	sorted := append([]broker.Bar(nil), bars...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Day < sorted[j].Day })
	for _, b := range sorted {
		yc, ok := yf[b.Day]
		if !ok || b.Day >= string(r.day) {
			continue
		}
		overlap++
		if closeDiffers(yc, b.Close, r) {
			return overlap, b.Day
		}
	}
	return overlap, ""
}

func closeDiffers(yfClose, ibClose string, r *runState) bool {
	a, err1 := parseRat(yfClose)
	b, err2 := parseRat(ibClose)
	if err1 != nil || err2 != nil {
		return true
	}
	return differs(a, b, r.j.m.RestateTolerance)
}
