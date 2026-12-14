package liquiditystate

import (
	"math"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// spreadAbove: one evidence per non-calendar day of the window with its spread against the
// +SpreadBP line; the rule fires when at least MinDays of them are above it.
func spreadAbove(r Rules, window []row) ([]api.Evidence, bool) {
	var out []api.Evidence
	n := 0
	for _, x := range window {
		hot := x.spreadBP > r.SpreadBP
		if hot {
			n++
		}
		out = append(out, api.Evidence{Rule: "spread_above", Series: api.SpreadName, Day: x.day,
			Value: num(x.spreadBP), Threshold: num(r.SpreadBP), Fired: hot})
	}
	return out, n >= r.MinDays
}

// eps absorbs the float error of decimal rates held as float64.
const eps = 1e-9

// levelRules are the rules on the latest non-calendar day: quantity (SRF) and level (target
// range, IORB) checks. tight holds the evidence that makes the state tight; usage is the SRF
// usage evidence that makes it somewhat tight.
func levelRules(r Rules, in api.Input, day row) (tight []api.Evidence, usage api.Evidence) {
	at := func(id string) float64 {
		p, _ := latestAtOrBefore(in.Series[id], day.day)
		return p.Value
	}
	sofr, upper, dff, iorb, srf := at(api.SOFR), at(api.DFEDTARU), at(api.DFF), at(api.IORB), at(api.RPONTTLD)
	tight = []api.Evidence{
		{Rule: "sofr_at_target_upper", Series: api.SOFR, Day: day.day, Value: num(sofr), Threshold: num(upper), Fired: sofr+eps >= upper},
		{Rule: "dff_above_iorb", Series: api.DFF, Day: day.day, Value: num(dff), Threshold: num(iorb), Fired: dff-iorb > eps},
		{Rule: "srf_above", Series: api.RPONTTLD, Day: day.day, Value: num(srf), Threshold: num(r.SRFUSD), Fired: srf > r.SRFUSD},
	}
	usage = api.Evidence{Rule: "srf_used", Series: api.RPONTTLD, Day: day.day, Value: num(srf), Threshold: num(r.SRFUsedUSD), Fired: srf > r.SRFUsedUSD}
	return tight, usage
}

// spreadRun: one evidence per window day against the +TightSpreadBP line; a day is fired when it
// is part of TightRun or more consecutive days above it. fired says whether any day is.
func spreadRun(r Rules, window []row) ([]api.Evidence, bool) {
	out := make([]api.Evidence, len(window))
	anyRun := false
	for i := 0; i < len(window); {
		j := i
		for j < len(window) && window[j].spreadBP > r.TightSpreadBP {
			j++
		}
		run := j-i >= r.TightRun
		anyRun = anyRun || run
		for k := i; k < max(j, i+1); k++ {
			out[k] = api.Evidence{Rule: "spread_run_above", Series: api.SpreadName, Day: window[k].day,
				Value: num(window[k].spreadBP), Threshold: num(r.TightSpreadBP), Fired: run && k < j}
		}
		i = max(j, i+1)
	}
	return out, anyRun
}

// srfCalendarAbove: when the latest business day carries a calendar label, its RPONTTLD above
// SRFUSD fires (somewhat tight). Nil when the latest day is not a calendar day.
func srfCalendarAbove(r Rules, in api.Input, rows []row) (*api.Evidence, bool) {
	if len(rows) == 0 || !rows[len(rows)-1].calendar {
		return nil, false
	}
	last := rows[len(rows)-1]
	p, _ := latestAtOrBefore(in.Series[api.RPONTTLD], last.day)
	e := api.Evidence{Rule: "srf_calendar_above", Series: api.RPONTTLD, Day: last.day, Value: num(p.Value),
		Threshold: num(r.SRFUSD), Fired: p.Value > r.SRFUSD, Note: strings.Join(last.labels, ",")}
	return &e, e.Fired
}

// baselineAfterQuarterEnd compares the mean spread of the first BaselineDays non-calendar days
// after the latest quarter end with the same figure of the quarter end before it. It fires when
// the latest is higher by more than BaselineMarginBP, and only while at most BaselineValidDays
// non-calendar days have passed since the latest window ended; later the evidence is listed with
// Fired=false and a Note saying it expired. No evidence when either quarter end lacks
// BaselineDays such days.
func baselineAfterQuarterEnd(r Rules, rows []row) (api.Evidence, bool) {
	type base struct {
		day   string
		mean  float64
		endAt int // index in rows of the last day of the measuring window
	}
	var bases []base
	for i, x := range rows {
		if !slices.Contains(x.labels, string(fundingcalapi.QuarterEnd)) {
			continue
		}
		sum, n := 0.0, 0
		for j, y := range rows[i+1:] {
			if y.calendar {
				continue
			}
			sum += y.spreadBP
			if n++; n == r.BaselineDays {
				bases = append(bases, base{string(x.day), sum / float64(n), i + 1 + j})
				break
			}
		}
	}
	if len(bases) < 2 {
		return api.Evidence{}, false
	}
	last, prev := bases[len(bases)-1], bases[len(bases)-2]
	age := 0
	for _, y := range rows[last.endAt+1:] {
		if !y.calendar {
			age++
		}
	}
	fired := last.mean > prev.mean+r.BaselineMarginBP
	note := last.day + " vs " + prev.day
	if age > r.BaselineValidDays {
		fired, note = false, note+" expired"
	}
	return api.Evidence{Rule: "baseline_after_quarter_end", Series: api.SpreadName, Day: contracts.Day(last.day),
		Value: num(math.Round(last.mean*1e4) / 1e4), Threshold: num(math.Round((prev.mean+r.BaselineMarginBP)*1e4) / 1e4),
		Fired: fired, Note: note}, true
}

// ample: SOFR under IORB on each of the last AmpleDays non-calendar days, the RRP balance at least
// AmpleRRPUSD and no SRF usage above SRFUsedUSD on the latest one. fired says all three hold.
func ample(r Rules, in api.Input, rows []row) ([]api.Evidence, bool) {
	days := lastNonCalendar(rows, r.AmpleDays)
	if len(days) < r.AmpleDays {
		return nil, false
	}
	latest := days[len(days)-1]
	below := true
	for _, x := range days {
		below = below && x.spreadBP < 0
	}
	rrp, _ := latestAtOrBefore(in.Series[api.RRPONTSYD], latest.day)
	srf, _ := latestAtOrBefore(in.Series[api.RPONTTLD], latest.day)
	ev := []api.Evidence{
		{Rule: "ample_sofr_below_iorb", Series: api.SpreadName, Day: latest.day, Value: num(latest.spreadBP), Threshold: "0", Fired: below},
		{Rule: "ample_rrp_positive", Series: api.RRPONTSYD, Day: latest.day, Value: num(rrp.Value), Threshold: num(r.AmpleRRPUSD), Fired: rrp.Value >= r.AmpleRRPUSD},
		{Rule: "ample_srf_zero", Series: api.RPONTTLD, Day: latest.day, Value: num(srf.Value), Threshold: num(r.SRFUsedUSD), Fired: srf.Value <= r.SRFUsedUSD},
	}
	return ev, ev[0].Fired && ev[1].Fired && ev[2].Fired
}
