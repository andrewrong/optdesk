// Package sectortrend follows each sector fund against the S&P 500 week by week. Pure: exact
// decimals, no clock, no I/O.
package sectortrend

import (
	"cmp"
	"math/big"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	weekCount = 12
	nearWeeks = 4
)

var _ sectortrendapi.ComputeFunc = Compute

// Compute implements sectortrendapi.ComputeFunc.
func Compute(in sectortrendapi.Input) sectortrendapi.Result {
	var out sectortrendapi.Result
	bench := closesOf(in.Benchmark)
	ends := weekEnds(in.Benchmark, in.Day)
	if len(in.Benchmark.Days) == 0 {
		out.Reason = compute.NoInput
		return out
	}
	if len(ends) <= weekCount {
		out.Reason = compute.ShortHistory
		return out
	}
	if _, lacks := lacking(bench, ends); lacks {
		out.Reason = liquidityapi.MissingInput
		return out
	}
	for i := range weekCount {
		out.Weeks = append(out.Weeks, sectortrendapi.Week{From: ends[i], To: ends[i+1], Open: open(ends[i+1], in.Day)})
	}
	var sizes []*big.Rat // of Near, by out.Funds
	before := weekEnds(in.Benchmark, dayBefore(in.Benchmark, ends[weekCount]))
	_, benchShort := lacking(bench, before)
	hasBefore := len(before) == weekCount+1 && !benchShort
	for _, s := range in.Funds {
		closes := closesOf(s)
		if day, lacks := lacking(closes, ends); lacks {
			left := sectortrendapi.Left{Symbol: s.Symbol, Name: s.Name, Reason: liquidityapi.MissingInput, Day: day}
			if len(s.Days) == 0 {
				left.Reason, left.Day = compute.NoInput, ""
			}
			out.Left = append(out.Left, left)
			continue
		}
		near, earlier := spans(closes, bench, ends)
		f := sectortrendapi.Fund{
			Symbol: s.Symbol, Name: s.Name,
			Near: text(near), Earlier: text(earlier), State: stateOf(near, earlier),
		}
		for i := range weekCount {
			g := gap(closes, bench, ends[i], ends[i+1])
			f.Cells = append(f.Cells, sectortrendapi.Cell{Gap: text(g), Band: bandOf(g)})
		}
		_, short := lacking(closes, before)
		if hasBefore && !short {
			f.Previous = stateOf(spans(closes, bench, before))
			f.Changed = f.Previous != f.State
		}
		out.Funds = append(out.Funds, f)
		sizes = append(sizes, new(big.Rat).Abs(near))
	}
	out.Funds = ordered(out.Funds, sizes)
	return out
}

// ordered sorts the funds by state, then by size, greatest first; ties keep the input order.
func ordered(funds []sectortrendapi.Fund, sizes []*big.Rat) []sectortrendapi.Fund {
	states := []string{sectortrendapi.StateTurningUp, sectortrendapi.StateRising, sectortrendapi.StateUnclear,
		sectortrendapi.StateTurningDown, sectortrendapi.StateFalling}
	at := make([]int, len(funds))
	for i := range at {
		at[i] = i
	}
	slices.SortStableFunc(at, func(a, b int) int {
		if c := cmp.Compare(slices.Index(states, funds[a].State), slices.Index(states, funds[b].State)); c != 0 {
			return c
		}
		return sizes[b].Cmp(sizes[a])
	})
	var out []sectortrendapi.Fund
	for _, i := range at {
		out = append(out, funds[i])
	}
	return out
}

// gap is the fund's percent change minus the benchmark's between two days.
func gap(fund, bench map[contracts.Day]*big.Rat, from, to contracts.Day) *big.Rat {
	return new(big.Rat).Sub(change(fund, from, to), change(bench, from, to))
}

// spans are the gaps over the near weeks and over the weeks before them.
func spans(fund, bench map[contracts.Day]*big.Rat, ends []contracts.Day) (near, earlier *big.Rat) {
	mid := weekCount - nearWeeks
	return gap(fund, bench, ends[mid], ends[weekCount]), gap(fund, bench, ends[0], ends[mid])
}

// dayBefore is the newest day of the series before day, empty when there is none.
func dayBefore(s blockapi.CloseIn, day contracts.Day) contracts.Day {
	for _, d := range s.Days {
		if d < day {
			return d
		}
	}
	return ""
}

// weekEnds are the newest weekCount+1 week end days up to day, oldest first.
func weekEnds(s blockapi.CloseIn, day contracts.Day) []contracts.Day {
	var ends []contracts.Day
	lastYear, lastWeek := 0, 0
	for i, d := range s.Days { // newest first: the first day of a week seen is its end
		t, err := time.Parse(time.DateOnly, string(d))
		if err != nil || d > day {
			continue
		}
		if y, w := t.ISOWeek(); i == 0 || y != lastYear || w != lastWeek {
			ends = append(ends, d)
			lastYear, lastWeek = y, w
		}
		if len(ends) == weekCount+1 {
			break
		}
	}
	slices.Reverse(ends)
	return ends
}

// open reports that the week ending on the close day end is not over as of day: without a
// calendar, a week whose last close is before Friday may still get one until its Saturday.
func open(end, day contracts.Day) bool {
	t, err := time.Parse(time.DateOnly, string(end))
	if err != nil {
		return false
	}
	ahead := int(time.Saturday - t.Weekday()) // days to the week's Saturday
	if t.Weekday() == time.Sunday {
		ahead = -1
	}
	return ahead > 1 && day < contracts.Day(t.AddDate(0, 0, ahead).Format(time.DateOnly))
}

func closesOf(s blockapi.CloseIn) map[contracts.Day]*big.Rat {
	m := make(map[contracts.Day]*big.Rat, len(s.Days))
	for i, d := range s.Days {
		if v, ok := new(big.Rat).SetString(s.Closes[i]); ok && v.Sign() > 0 {
			m[d] = v
		}
	}
	return m
}

// lacking is the newest of days without a usable close.
func lacking(closes map[contracts.Day]*big.Rat, days []contracts.Day) (contracts.Day, bool) {
	for _, d := range slices.Backward(days) {
		if closes[d] == nil {
			return d, true
		}
	}
	return "", false
}

// change is the percent change of the close from one day to another.
func change(closes map[contracts.Day]*big.Rat, from, to contracts.Day) *big.Rat {
	r := new(big.Rat).Quo(closes[to], closes[from])
	r.Sub(r, big.NewRat(1, 1))
	return r.Mul(r, big.NewRat(100, 1))
}

func stateOf(near, earlier *big.Rat) string {
	switch {
	case new(big.Rat).Abs(near).Cmp(big.NewRat(1, 1)) < 0:
		return sectortrendapi.StateUnclear
	case near.Sign() > 0 && earlier.Sign() >= 0:
		return sectortrendapi.StateRising
	case near.Sign() > 0:
		return sectortrendapi.StateTurningUp
	case earlier.Sign() >= 0:
		return sectortrendapi.StateTurningDown
	default:
		return sectortrendapi.StateFalling
	}
}

func bandOf(gap *big.Rat) string {
	switch {
	case gap.Cmp(big.NewRat(3, 1)) >= 0:
		return sectortrendapi.BandStrongMore
	case gap.Cmp(big.NewRat(1, 1)) >= 0:
		return sectortrendapi.BandStrong
	case gap.Cmp(big.NewRat(-1, 1)) > 0:
		return sectortrendapi.BandFlat
	case gap.Cmp(big.NewRat(-3, 1)) > 0:
		return sectortrendapi.BandWeak
	default:
		return sectortrendapi.BandWeakMore
	}
}

// text is x with 1 decimal place, half-even.
func text(x *big.Rat) string {
	n := new(big.Int).Mul(x.Num(), big.NewInt(10))
	q, m := new(big.Int).DivMod(n, x.Denom(), new(big.Int)) // floor, m >= 0
	if c := new(big.Int).Lsh(m, 1).Cmp(x.Denom()); c > 0 || c == 0 && q.Bit(0) == 1 {
		q.Add(q, big.NewInt(1))
	}
	return new(big.Rat).SetFrac(q, big.NewInt(10)).FloatString(1)
}
