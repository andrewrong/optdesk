// Package volpg reads the volatility indices from the preferred source of the priority table over PostgreSQL.
package volpg

import (
	"math"
	"slices"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// Pick chooses, for each day that either source has, the value and its source. order is the sources by priority,
// the preferred first; by holds the values of each source by day.
//
// A source whose newest day is older than the other's is stale and is put behind the other. For a day the first
// source of the order that has a value wins; the other is used only when it has none. When both have a value and
// they differ by more than vol.DivergenceTolerance of the winning value, the winner stays and the day is marked
// Diverged. The result is ascending by day.
func Pick(order []vol.Source, by map[vol.Source]map[contracts.Day]float64) []vol.Point {
	order = freshFirst(order, by)
	days := map[contracts.Day]struct{}{}
	for _, s := range order {
		for d := range by[s] {
			days[d] = struct{}{}
		}
	}
	out := make([]vol.Point, 0, len(days))
	for d := range days {
		out = append(out, pickDay(order, by, d))
	}
	slices.SortFunc(out, func(a, b vol.Point) int { return compareDay(a.Day, b.Day) })
	return out
}

func compareDay(a, b contracts.Day) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// newest is the latest day of the values, "" when there is none.
func newest(vals map[contracts.Day]float64) contracts.Day {
	var n contracts.Day
	for d := range vals {
		n = max(n, d)
	}
	return n
}

// freshFirst orders the sources by the newest day they have, newest first, keeping the priority among equals.
func freshFirst(order []vol.Source, by map[vol.Source]map[contracts.Day]float64) []vol.Source {
	out := slices.Clone(order)
	slices.SortStableFunc(out, func(a, b vol.Source) int { return compareDay(newest(by[b]), newest(by[a])) })
	return out
}

func pickDay(order []vol.Source, by map[vol.Source]map[contracts.Day]float64, d contracts.Day) vol.Point {
	var p vol.Point
	found := false
	for _, s := range order {
		v, ok := by[s][d]
		if !ok {
			continue
		}
		if !found {
			p, found = vol.Point{Day: d, Value: v, Source: s}, true
			continue
		}
		if math.Abs(v-p.Value) > vol.DivergenceTolerance*math.Abs(p.Value) {
			p.Diverged = true
		}
	}
	return p
}
