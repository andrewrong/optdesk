// Package cashvalueapi declares the per share value of a company from its last four quarters
// of free cash flow, and the growth its price implies. Declarations only, decimal text, no
// clock, no I/O.
package cashvalueapi

import "github.com/andrewrong/optdesk/internal/compute/companydataapi"

// The states of a Result and of its implied growth.
const (
	StateOK      = "ok"
	StateNoValue = "no_value"    // Result.Reason says why; there is no number
	StateAbove   = "above_range" // the implied growth is above the search range
	StateBelow   = "below_range" // the implied growth is below the search range
)

// The reason codes of a Result without numbers.
const (
	ReasonFinancial      = "financial_sic"       // SIC in the financial range
	ReasonNonPositiveFCF = "non_positive_fcf"    // the last four quarters sum to zero or less
	ReasonTooFewQuarters = "too_few_quarters"    // fewer than Params.MinQuarters
	ReasonMissingCell    = "missing_cell"        // Result.Detail names what is missing
	ReasonShareBasis     = "share_basis_changed" // a split or another change of the share count
	ReasonBadPrice       = "bad_price"           // the price is not a positive number
	ReasonBadParams      = "bad_params"          // a parameter is not usable
)

// Params are the constants of the calculation; rates are decimal fractions ("0.10"). The zero
// value means the defaults of the implementation.
type Params struct {
	DiscountRate, LowerRate, HigherRate string // the values' rate, and the two extra rates of the neutral value
	TerminalGrowth                      string // growth of the last explicit year and for ever after
	Years                               int    // explicit years; growth falls in a straight line over them
	NeutralMin, NeutralMax              string // bounds of the neutral first year growth
	LowStep, LowFloor, HighStep         string // conservative = max(neutral - LowStep, LowFloor); optimistic = neutral + HighStep
	SearchLow, SearchHigh               string // bounds of the implied growth
	ShareJump                           string // adjacent share counts may differ by this fraction
	FinancialSICFrom, FinancialSICTo    int
	MinQuarters                         int
}

// Input is one company. Quarters are newest first.
type Input struct {
	Quarters []companydataapi.Quarter
	Price    string
	SIC      string
	Params   Params
}

// Tier is one case: the first year growth and the value per share it gives.
type Tier struct{ Growth, Value string }

// Result holds the numbers when State is StateOK, else only State, Reason and Detail.
type Result struct {
	State, Reason, Detail string

	Conservative, Neutral, Optimistic Tier
	// ImpliedState is StateOK, StateAbove or StateBelow; ImpliedGrowth is empty unless StateOK.
	ImpliedState, ImpliedGrowth string
	// The neutral value at the lower and at the higher discount rate.
	NeutralAtLowerRate, NeutralAtHigherRate string

	FreeCash string   // the sum of the four quarters
	Shares   string   // diluted shares of the newest quarter
	Quarters []string // labels of the four quarters, newest first
}

// ComputeFunc forms the result. Implementation: internal/compute/cashvalue.
type ComputeFunc func(in Input) Result
