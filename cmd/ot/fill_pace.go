package main

import (
	"context"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// The pace of the asks for new values. How often a macro series publishes is not reliably known, so the next value is
// expected one usual interval of the stored observations after the newest one. Until then the days after the newest
// observation are not asked, and from then on at most twice a day. Holes before it are asked as usual.

const (
	// paceLookback is how many days of stored observations give the usual interval.
	paceLookback = 400
	// paceMinPoints is the fewest observations that give an interval; with fewer every due day is asked.
	paceMinPoints = 3
	// paceAsksPerDay is how often a day the new values of a series are asked for.
	paceAsksPerDay = 2
)

// paceKey is one subject of one dataset.
type paceKey struct{ dataset, subject string }

// askCount is the number of requests for new values made on one day.
type askCount struct {
	day contracts.Day
	n   int
}

// history are the observation days of the set in the lookback before due, empty for a set that is not paced.
func (p *fillPass) history(ctx context.Context, set fillSet, due contracts.Day) (map[string][]contracts.Day, error) {
	if !set.paced {
		return nil, nil
	}
	return p.valued(ctx, set, addDays(due, -paceLookback), due)
}

// askable are the days of expected the subject may be asked for today, given its stored observation days.
func (p *fillPass) askable(set fillSet, subject string, observed, expected []contracts.Day, today contracts.Day) []contracts.Day {
	key := paceKey{set.dataset, subject}
	delete(p.newest, key)
	if len(observed) < paceMinPoints {
		return expected
	}
	newest := observed[len(observed)-1]
	p.newest[key] = newest
	asked := p.asks[key]
	if today >= addDays(newest, usualInterval(observed)) && (asked.day != today || asked.n < paceAsksPerDay) {
		return expected
	}
	i, found := slices.BinarySearch(expected, newest)
	if found {
		i++
	}
	return expected[:i]
}

// countAsk counts, once for each subject of the request, a request that asks for days after its newest observation.
func (p *fillPass) countAsk(dataset string, asked map[string][]fillprogress.Range, today contracts.Day, counted map[paceKey]bool) {
	for subject, ranges := range asked {
		key := paceKey{dataset, subject}
		newest, paced := p.newest[key]
		if !paced || counted[key] || !slices.ContainsFunc(ranges, func(r fillprogress.Range) bool { return r.To > newest }) {
			continue
		}
		counted[key] = true
		count := p.asks[key]
		if count.day != today {
			count = askCount{day: today}
		}
		count.n++
		p.asks[key] = count
	}
}

// usualInterval is the median number of calendar days between the observation days, which are ascending and at least two.
func usualInterval(days []contracts.Day) int {
	gaps := make([]int, 0, len(days)-1)
	for i := 1; i < len(days); i++ {
		from, _ := completeness.ObservationDay(days[i-1]).Time()
		to, _ := completeness.ObservationDay(days[i]).Time()
		gaps = append(gaps, int(to.Sub(from)/(24*time.Hour)))
	}
	slices.Sort(gaps)
	return gaps[len(gaps)/2]
}
