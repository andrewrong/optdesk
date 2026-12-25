package computefigures

import (
	"fmt"
	"strconv"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	tablePriceBar = "obs.price_bar"
	basisTrades   = "trades"
)

// hvOn is true when the job has a price bar reader; without one the HV30 step is skipped.
func (j *job) hvOn() bool { return j.stores.PriceBars != nil }

// runHv30 stores the HV30 of each underlying from its winner "trades" closes (never adjusted_last, never
// IBKR's own figure). Fewer closes than the rule needs, none, or a newest one dated before the reading day is a missing reading.
// It first recomputes the earlier days on which the reading of the target is still missing.
func (r *runState) runHv30(ts []target) {
	for _, t := range ts {
		if r.ctx.Err() != nil {
			r.failStore(r.ctx.Err())
			return
		}
		r.recomputeMissing(t, func(sub *runState, t target) { sub.hvOne(target{rule: t.rule, subj: t.subj}) })
		r.hvOne(t)
	}
}

// hvOne stores the HV30 reading of one target for the day of r.
func (r *runState) hvOne(t target) {
	rows, err := r.j.stores.PriceBars.PriceBars(r.ctx, t.subj.id, basisTrades, shiftDay(r.day, -r.j.windowDays(r.j.m.Hv30, tablePriceBar)), r.day)
	if err != nil {
		r.failStore(fmt.Errorf("computefigures: price bars of %s: %w", t.subj.name, err))
		return
	}
	closes := make(compute.Series, 0, len(rows))
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		v, perr := strconv.ParseFloat(row.Close, 64)
		if perr != nil {
			v = 0 // the core answers bad_input for a close that is not above zero
		}
		d := dayOf(row.SessionDay)
		closes = append(closes, compute.Point{Day: d, Value: v})
		lines = append(lines, string(d)+"|"+row.Close)
	}
	if t.awaitBar && len(closes) > 0 && closes[len(closes)-1].Day < r.day {
		r.fail(contracts.Retryable, fmt.Errorf("computefigures: %s of %s: the close of %s has not arrived", t.rule.ID, t.subj.name, r.day))
		return
	}
	if t.awaitBar {
		r.recomputeAffected(t, rows, closes)
	}
	got := map[string]held{}
	r.haveBars(got, t.subj.name, newestClose(closes), r.day)
	t.needs = r.needs(t, got)
	hash, ok := r.barsHash(t.subj.id, lines, r.j.depthOf(t.rule.ID), nil, t.rule.ID)
	if !ok || r.unchanged(t, hash) {
		return
	}
	f := r.j.figs.HistoricalVol(t.rule.ID, closes, r.day)
	if n := len(closes); n > 0 && closes[n-1].Day < r.day {
		// the reading day is a session day of the market: a newest close before it means a session is missing.
		f.Status, f.Reason, f.DataDay, f.Value = compute.StatusMissing, compute.StaleInput, closes[n-1].Day, 0
	}
	in := []input{{table: tablePriceBar, keys: []string{strconv.FormatInt(t.subj.id, 10) + "|" + basisTrades}}}
	r.store(t, f, hash, in, hvParams(t.rule))
}

// hvParams is data_day, observations and the window (the rule's N) of an HV reading.
func hvParams(rule compute.Rule) paramsOf {
	return func(f compute.Figure) []param {
		ps := parameters(rule, false, f)
		n := float64(rule.N)
		return append(ps, param{name: "window", num: &n})
	}
}
