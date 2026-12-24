// Package masterchange computes masterchangeapi.Func: what a 13F manager changed from quarter to quarter.
package masterchange

import (
	"math/big"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// Compute is the masterchangeapi.Func.
func Compute(in masterchangeapi.Input, p masterchangeapi.Params) (masterchangeapi.Result, error) {
	rule, err := parseParams(p)
	if err != nil {
		return masterchangeapi.Result{}, err
	}
	excluded := map[string]bool{}
	for _, c := range in.ExcludedCUSIPs {
		excluded[normalCUSIP(c)] = true
	}
	out := masterchangeapi.Result{Version: masterchangeapi.RulesVersion}
	var prev book
	var prevMonth int
	var before []*big.Rat // A of the comparable quarters so far
	for _, q := range in.Quarters {
		month, err := monthOf(q.Period)
		if err != nil {
			return masterchangeapi.Result{}, err
		}
		if month <= prevMonth {
			return masterchangeapi.Result{}, invalid("period %s is not after the one before", q.Period)
		}
		for _, f := range q.Filings {
			if err := check(f); err != nil {
				return masterchangeapi.Result{}, err
			}
		}
		cur := holdings(q.Filings, excluded)
		r := masterchangeapi.QuarterResult{Period: q.Period, V: cur.v, Holdings: cur.rows()}
		switch {
		case !cur.filed:
			r.Status = masterchangeapi.StatusMissing
		case !prev.filed || month-prevMonth != 3 || q.EntityChanged:
			r.Status = masterchangeapi.StatusNotComparable
		default:
			list, activity := rule.changes(prev, cur)
			r.Status, r.Changes, r.A = masterchangeapi.StatusOK, list, text(activity)
			r.M, r.State = rule.state(activity, before)
			before = append(before, activity)
		}
		out.Quarters = append(out.Quarters, r)
		prev, prevMonth = cur, month
	}
	return out, nil
}

// monthOf counts the months of a period, so that neighbouring quarters are 3 apart.
func monthOf(period contracts.Day) (int, error) {
	day, err := time.Parse(time.DateOnly, string(period))
	if err != nil {
		return 0, invalid("period %q is not a day", period)
	}
	return day.Year()*12 + int(day.Month()), nil
}
