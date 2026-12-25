package sectortrend_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	"github.com/andrewrong/optdesk/internal/compute/sectortrend"
	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
)

// covers: A1
func TestSectorTrendRealCloses(t *testing.T) {
	t.Parallel()
	got := sectortrend.Compute(sample(t))
	for _, want := range []struct{ symbol, near, state string }{
		{"XLC", "8.0", sectortrendapi.StateRising},
		{"XLK", "2.9", sectortrendapi.StateTurningUp},
		{"SMH", "0.3", sectortrendapi.StateUnclear},
	} {
		if f := fundOf(t, got, want.symbol); f.Near != want.near || f.State != want.state {
			t.Errorf("%s: near %s state %s, want %s %s", want.symbol, f.Near, f.State, want.near, want.state)
		}
	}
}

// covers: A2
func TestSectorTrendWeeklyCells(t *testing.T) {
	t.Parallel()
	cells := fundOf(t, sectortrend.Compute(sample(t)), "SMH").Cells
	if len(cells) != 12 {
		t.Fatalf("SMH has %d cells, want 12", len(cells))
	}
	for i, want := range []sectortrendapi.Cell{
		{Gap: "7.1", Band: sectortrendapi.BandStrongMore},
		{Gap: "-6.4", Band: sectortrendapi.BandWeakMore},
	} {
		if cells[10+i] != want {
			t.Errorf("SMH cell %d = %+v, want %+v", 10+i, cells[10+i], want)
		}
	}
}

// covers: A3
func TestSectorTrendShortWeek(t *testing.T) {
	t.Parallel()
	// 12-25 is a holiday: the last week ends on Thursday 12-24. With Friday 12-11 taken from
	// every series that week ends on Thursday 12-10.
	in := sample(t)
	in.Benchmark = without(in.Benchmark, "2026-12-11")
	for i := range in.Funds {
		in.Funds[i] = without(in.Funds[i], "2026-12-11")
	}
	weeks := sectortrend.Compute(in).Weeks
	if len(weeks) != 12 {
		t.Fatalf("%d weeks, want 12", len(weeks))
	}
	for i, want := range map[int]sectortrendapi.Week{
		0:  {From: "2026-10-02", To: "2026-10-09"},
		9:  {From: "2026-12-04", To: "2026-12-10"},
		10: {From: "2026-12-10", To: "2026-12-18"},
		11: {From: "2026-12-18", To: "2026-12-24", Open: true},
	} {
		if weeks[i] != want {
			t.Errorf("week %d = %+v, want %+v", i, weeks[i], want)
		}
	}
}

// From Saturday on, a week that ended on a Thursday is over.
func TestSectorTrendWeekOver(t *testing.T) {
	t.Parallel()
	in := sample(t)
	in.Day = "2026-12-26"
	weeks := sectortrend.Compute(in).Weeks
	if len(weeks) != 12 || weeks[11].Open {
		t.Fatalf("weeks = %+v, want the last one over", weeks)
	}
}

// covers: A4
func TestSectorTrendChangedToday(t *testing.T) {
	t.Parallel()
	// Without 12-24 SMH's near gap is 1.8 (turning up, not unclear) and XLE's -1.05 (turning
	// down, not unclear).
	want := map[string]string{"SMH": sectortrendapi.StateTurningUp, "XLE": sectortrendapi.StateTurningDown}
	got := sectortrend.Compute(sample(t))
	if len(got.Funds) != len(symbols) {
		t.Fatalf("%d funds, want %d", len(got.Funds), len(symbols))
	}
	for _, f := range got.Funds {
		before, changed := want[f.Symbol]
		if !changed {
			before = f.State
		}
		if f.Changed != changed || f.Previous != before {
			t.Errorf("%s: state %s previous %s changed %v, want previous %s changed %v",
				f.Symbol, f.State, f.Previous, f.Changed, before, changed)
		}
	}
}

// covers: A5
func TestSectorTrendMissingFund(t *testing.T) {
	t.Parallel()
	all := sectortrend.Compute(sample(t))
	in := sample(t)
	in.Funds[0] = blockapi.CloseIn{Symbol: "XLC", Name: "XLC"} // no close at all
	in.Funds[1] = without(in.Funds[1], "2026-11-13")           // XLK lacks one week end
	in.Funds[2].Closes = slices.Clone(in.Funds[2].Closes)
	in.Funds[2].Closes[0] = "n/a" // SMH's close of 12-24 is not a number
	got := sectortrend.Compute(in)
	want := []sectortrendapi.Left{
		{Symbol: "XLC", Name: "XLC", Reason: compute.NoInput},
		{Symbol: "XLK", Name: "XLK", Reason: liquidityapi.MissingInput, Day: "2026-11-13"},
		{Symbol: "SMH", Name: "SMH", Reason: liquidityapi.MissingInput, Day: "2026-12-24"},
	}
	if !slices.Equal(got.Left, want) {
		t.Errorf("left = %+v, want %+v", got.Left, want)
	}
	if len(got.Funds) != 9 {
		t.Fatalf("%d funds ranked, want 9", len(got.Funds))
	}
	for _, f := range got.Funds {
		if other := fundOf(t, all, f.Symbol); !reflect.DeepEqual(f, other) {
			t.Errorf("%s = %+v, want it as with all funds %+v", f.Symbol, f, other)
		}
	}
}

// Without twelve weeks of the benchmark there is no result, only a reason.
func TestSectorTrendShortBenchmark(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		keep int
		want compute.Reason
	}{"none": {0, compute.NoInput}, "twenty days": {20, compute.ShortHistory}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := sample(t)
			in.Benchmark.Days, in.Benchmark.Closes = in.Benchmark.Days[:tc.keep], in.Benchmark.Closes[:tc.keep]
			got := sectortrend.Compute(in)
			if got.Reason != tc.want || got.Weeks != nil || got.Funds != nil {
				t.Fatalf("result = %+v, want only reason %s", got, tc.want)
			}
		})
	}
}

// covers: A6
func TestSectorTrendOrder(t *testing.T) {
	t.Parallel()
	// Turning up, rising, unclear, turning down; inside a state the larger near gap first:
	// XLK 2.85; XLC 8.04; XLE 0.91, XLI 0.87, XLRE 0.64, SMH 0.32; XLB 6.27, XLP 5.65,
	// XLF 3.49, XLV 3.11, XLY 2.48, XLU 1.75.
	want := []string{"XLK", "XLC", "XLE", "XLI", "XLRE", "SMH", "XLB", "XLP", "XLF", "XLV", "XLY", "XLU"}
	var got []string
	for _, f := range sectortrend.Compute(sample(t)).Funds {
		got = append(got, f.Symbol)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

// No fund of the sample is falling. With XLB's oldest close raised it trailed the benchmark in the
// earlier weeks too; it then comes after every turning down fund, although its near gap is the
// largest of them.
func TestSectorTrendOrderFalling(t *testing.T) {
	t.Parallel()
	in := sample(t)
	xlb := &in.Funds[slices.Index(symbols, "XLB")]
	xlb.Closes = slices.Clone(xlb.Closes)
	xlb.Closes[len(xlb.Closes)-1] = "1000" // the close of 10-02
	got := sectortrend.Compute(in)
	if f := fundOf(t, got, "XLB"); f.Near != "-6.3" || f.State != sectortrendapi.StateFalling {
		t.Errorf("XLB: near %s state %s, want -6.3 %s", f.Near, f.State, sectortrendapi.StateFalling)
	}
	want := []string{"XLK", "XLC", "XLE", "XLI", "XLRE", "SMH", "XLP", "XLF", "XLV", "XLY", "XLU", "XLB"}
	var order []string
	for _, f := range got.Funds {
		order = append(order, f.Symbol)
	}
	if !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

// A benchmark close that is no number gives a reason, not a crash: on a week end there is no
// result; on the week end only Previous needs, there is no Previous.
func TestSectorTrendBadBenchmarkClose(t *testing.T) {
	t.Parallel()
	in := sample(t)
	in.Benchmark.Closes = slices.Clone(in.Benchmark.Closes)
	in.Benchmark.Closes[0] = "n/a"
	if got := sectortrend.Compute(in); got.Reason != liquidityapi.MissingInput || got.Funds != nil {
		t.Errorf("bad newest close: result = %+v", got)
	}
	in = sample(t)
	in.Benchmark.Closes = slices.Clone(in.Benchmark.Closes)
	in.Benchmark.Closes[slices.Index(in.Benchmark.Days, "2026-12-23")] = "0" // a week end only without 12-24
	got := sectortrend.Compute(in)
	if f := fundOf(t, got, "SMH"); f.Previous != "" || f.Changed {
		t.Errorf("SMH previous %q changed %v, want none", f.Previous, f.Changed)
	}
}
