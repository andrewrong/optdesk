package datacheck

import (
	"errors"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store/finding"
)

// perMarketRules are the rules an instance that does not take the rest runs: the ones that judge a dataset by the
// calendar it is expected under. Every other rule reads US-only or cross-market data and runs in the instance that
// takes the rest, so a finding is stored and announced once.
var perMarketRules = []string{
	finding.RuleCaptureGap, finding.RulePlanAbsent, finding.RuleGapUnclosed, finding.RuleEarningsCoverage,
	finding.RuleBarOHLCShape,
}

// WithMarket makes j, a job built by New, the instance of one market: it runs under m.ID on the calendar and offset
// of m, after the jobs of m.After, and judges only the datasets expected under the calendars m takes. The instance
// that takes the rest (the first market) also judges the datasets under a calendar no instance has (the account-level
// and the cross-market ones) and the datasets no expected list names, and runs the rules that are not per market.
// It returns j.
func WithMarket(j contracts.Job, m shared.Market) (contracts.Job, error) {
	jb, ok := j.(*job)
	if !ok || m.ID == "" || m.Calendar == "" {
		return nil, errors.New("datacheck: a market needs a job built by New, an id and a calendar")
	}
	jb.m.ID, jb.m.Schedule.Calendar, jb.m.Schedule.Offset = m.ID, m.Calendar, m.Offset
	jb.scope = &m
	if !m.Rest {
		jb.rules = slices.DeleteFunc(slices.Clone(jb.rules), func(r Rule) bool { return !slices.Contains(perMarketRules, r.ID) })
	}
	return jb, nil
}

// After is the ids of the jobs the instance of a market follows; none for a job of every market.
func (j *job) After() []string {
	if j.scope == nil {
		return nil
	}
	return slices.Clone(j.scope.After)
}

// owner is who judges what: the zero value is the job of every market, which owns everything.
func (j *job) owner() (own func(calendar string) bool, rest bool) {
	if j.scope == nil {
		return nil, true
	}
	return j.scope.Takes, j.scope.Rest
}

// owns reports whether the instance judges the datasets expected under calendar.
func (in Input) owns(calendar string) bool { return in.Own == nil || in.Own(calendar) }

// ownsUnlisted reports whether the instance judges a dataset that no expected entry names.
func (in Input) ownsUnlisted() bool { return in.Own == nil || in.Rest }
