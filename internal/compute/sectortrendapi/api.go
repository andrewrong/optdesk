// Package sectortrendapi declares the weekly trend of the sector funds against the S&P 500:
// twelve weekly gaps, a state and an order. Declarations only, decimal text, no clock, no I/O.
package sectortrendapi

import (
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// The states of a Fund, in the order of Result.Funds. A gap of the near four weeks whose size is
// below 1 point is StateUnclear; else the signs of the near gap and of the eight weeks before it
// (exactly 0 counts as positive) give the others.
const (
	StateTurningUp   = "turning_up"   // near above, earlier below
	StateRising      = "rising"       // near above, earlier above
	StateUnclear     = "unclear"      // near gap below 1 point either way
	StateTurningDown = "turning_down" // near below, earlier above
	StateFalling     = "falling"      // near below, earlier below
)

// The strength bands of a Cell.
const (
	BandStrongMore = "strong_3_up" // gap 3 or more
	BandStrong     = "strong_1_3"  // 1 up to 3
	BandFlat       = "flat"        // size below 1
	BandWeak       = "weak_1_3"    // -1 down to above -3
	BandWeakMore   = "weak_3_up"   // -3 or less
)

// Input holds closes as of Day. Benchmark is SPY, Funds the sector funds; closes are newest
// first. A close dated after Day is not read.
type Input struct {
	Day       contracts.Day
	Benchmark blockapi.CloseIn
	Funds     []blockapi.CloseIn
}

// Week is one calendar week (Monday to Sunday): From is the close day the change is measured
// from (the end of the week before), To the last close day of the week. Open marks a week that
// is not over: its To is before its Friday and Day is not yet its Saturday.
type Week struct {
	From, To contracts.Day
	Open     bool
}

// Cell is the fund's percent change of one week minus the benchmark's, in points, 1 place.
type Cell struct {
	Gap, Band string
}

// Fund is one ranked fund. Near is the change over the last four weeks minus the benchmark's,
// Earlier that of the eight weeks before; both are changes over the whole span, not sums of cells.
// Previous is the state without the newest close day, empty when the closes do not reach back far
// enough for it; Changed is true when it is there and differs from State.
type Fund struct {
	Symbol, Name  string
	Near, Earlier string
	State         string
	Previous      string
	Changed       bool
	Cells         []Cell // oldest first, one for each of Result.Weeks
}

// Left is a fund that is not ranked. Day is the close day it lacks, empty when it has no close.
type Left struct {
	Symbol, Name string
	Reason       compute.Reason
	Day          contracts.Day
}

// Result holds twelve weeks oldest first and the funds ordered by state, then by the size of
// Near, greatest first. Reason is set, and all else empty, when the benchmark cannot give the weeks.
type Result struct {
	Weeks  []Week
	Funds  []Fund
	Left   []Left
	Reason compute.Reason
}

// ComputeFunc forms the result. Implementation: internal/compute/sectortrend.
type ComputeFunc func(in Input) Result
