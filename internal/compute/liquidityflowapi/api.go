// Package liquidityflowapi declares the Wednesday-point split of the weekly change of reserves
// (the H.4.1 liability identity) and the function that computes it. Declarations only: no
// function body. The one implementation is internal/compute/liquidityflow.Explain.
// Money is in whole USD, as the store holds it.
package liquidityflowapi

import (
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The series of the split. Reserves is WRBWFRBL, the Wednesday level of reserve balances.
const (
	WALCL      = "WALCL"      // Federal Reserve assets
	WRBWFRBL   = "WRBWFRBL"   // reserve balances
	WDTGAL     = "WDTGAL"     // Treasury General Account
	WLRRAL     = "WLRRAL"     // reverse repurchase agreements, all
	WLRRAFOIAL = "WLRRAFOIAL" // of which the foreign official pool
	WLFN       = "WLFN"       // currency in circulation
	// Level-only series: a gap in one of them blanks the level line, never the split.
	RRPONTSYD      = "RRPONTSYD"
	TLAACBW027SBOG = "TLAACBW027SBOG"
)

// FlowSeries are the series both Wednesdays must carry, in the order they are reported.
var FlowSeries = []string{WALCL, WRBWFRBL, WDTGAL, WLRRAL, WLRRAFOIAL, WLFN}

// FormulaVersion names the identity of this split; a change of a term or a sign raises it.
const FormulaVersion = "h41-flow-v1"

// DefaultMaxResidualRatio is the trial share of |change of reserves| a residual may reach.
const DefaultMaxResidualRatio = 0.25

// Observation is one stored value: its series, its observation day, the value and the instant it was stored.
type Observation struct {
	Series     string
	Day        contracts.Day
	Value      int64
	IngestedAt time.Time
}

// Week is the observations of one Wednesday by series id; an absent key is a missing input.
type Week map[string]Observation

// Input is two adjacent Wednesdays. Prev and Cur are the days the weeks must be on. Levels holds
// the level-only observations of Cur (RRPONTSYD, TLAACBW027SBOG; may be empty).
type Input struct {
	Prev, Cur        contracts.Day
	PrevWeek         Week
	CurWeek          Week
	Levels           Week
	MaxResidualRatio float64 // 0 means DefaultMaxResidualRatio
}

// Gap names an input that blocks the split. Week is "prev" or "cur"; Why is "missing" or "day_mismatch".
type Gap struct {
	Series string
	Week   string
	Why    string
}

// Term is one contribution to the change of reserves. Sign is +1 or -1: how the change of the
// series enters the identity. Contribution is Sign times the change, so the terms add up.
type Term struct {
	Name         string
	Series       string
	Sign         int
	Prev, Cur    Observation
	Contribution int64
}

// Levels are the balances shown beside the split. A field is valid only with its OK flag.
type Levels struct {
	Reserves     Observation
	ONRRP        Observation
	ONRRPOK      bool
	BankAssets   Observation
	BankAssetsOK bool
	// ReservesOverAssets is reserves over total bank assets in percent; ratio day is BankAssets.Day.
	ReservesOverAssets   float64
	ReservesOverAssetsOK bool
}

// Result is the split. Available false means Gaps (or Reason) say why; nothing else is set then.
type Result struct {
	Available      bool
	Reason         string // empty when Available; "input_gap" or "not_adjacent_wednesdays"
	Gaps           []Gap
	FormulaVersion string
	ReserveChange  int64
	// Terms: assets, TGA, foreign repo pool, other reverse repo, currency, residual; they sum to ReserveChange.
	Terms            []Term
	Residual         int64
	Reliable         bool
	MaxResidualRatio float64
	Levels           Levels
	Sentence         string // one Chinese sentence
}

// Func is the split; internal/compute/liquidityflow.Explain is its one implementation.
type Func func(in Input) Result
