// Package masterchangeapi declares the quarter-by-quarter changes of one 13F manager: the effective holdings and
// weights of each quarter, the action of each company, and the activity of the quarter. The rules and codes are in
// docs/contracts/compute.md ("Master changes"). Declarations only; the implementation is
// internal/compute/masterchange.
package masterchangeapi

import (
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// RulesVersion names the rule set of a Result.
const RulesVersion = "masters_rules_v1"

// Row is one holding row as filed. AmountType is "SH" or "PRN", PutCall "", "Put" or "Call", ValueUSD whole dollars.
type Row struct {
	Issuer     string
	CUSIP      string
	ValueUSD   int64
	Amount     int64
	AmountType string
	PutCall    string
}

// Filing is one filing of a quarter. Form is "13F-HR", "13F-HR/A", "13F-NT" or "13F-NT/A". AmendmentType is "" for
// an original, else "RESTATEMENT" or "NEW HOLDINGS". A zero AcceptedAt means SEC gave none.
type Filing struct {
	Accession     string
	Form          string
	AcceptedAt    time.Time
	AmendmentType string
	Rows          []Row
}

// Quarter is the filings of one report period. EntityChanged says the filer is not the same entity as in the
// quarter before, so the two cannot be compared.
type Quarter struct {
	Period        contracts.Day // the last day of a calendar quarter
	Filings       []Filing
	EntityChanged bool
}

// Input is one manager: the quarters in ascending period order and the CUSIPs left out of every figure.
type Input struct {
	Quarters       []Quarter
	ExcludedCUSIPs []string
}

// Params are the trial numbers of the rules. Ratios are decimal text.
type Params struct {
	SplitMinFactor    int    // smallest split or reverse split factor
	SplitMaxFactor    int    // largest one
	SplitTolerance    string // relative distance of the share factor from the whole number
	SplitValueLow     string // lowest share factor x price factor of a split
	SplitValueHigh    string // highest one
	CodeChangeMaxGap  string // largest market value difference of a code change, relative to the old value
	BigShiftMultiple  string // A at least this multiple of M, and
	BigShiftFloor     string // A at least this, is big_shift
	AdjustedFloor     string // A at least this is adjusted
	MedianMaxQuarters int    // comparable quarters before that M takes at most
	MedianMinQuarters int    // fewer than this give no M
}

// Status says what a quarter can be used for.
type Status string

// The statuses. A missing quarter has no holdings filing; a not_comparable one has holdings but no change.
const (
	StatusOK            Status = "ok"
	StatusMissing       Status = "missing"
	StatusNotComparable Status = "not_comparable"
)

// State is the word for the activity of a comparable quarter.
type State string

// The states.
const (
	StateBigShift    State = "big_shift"
	StateAdjusted    State = "adjusted"
	StateSteady      State = "steady"
	StateUnavailable State = "unavailable"
)

// Action is what a manager did with one company.
type Action string

// The actions.
const (
	ActionNew       Action = "new"
	ActionAdd       Action = "add"
	ActionReduce    Action = "reduce"
	ActionExit      Action = "exit"
	ActionUnchanged Action = "unchanged"
)

// Reason says which protection rule set a change to 0; "" for none.
type Reason string

// The reasons.
const (
	ReasonSplit         Reason = "split"
	ReasonCodeChange    Reason = "code_change"
	ReasonLateDisclosed Reason = "late_disclosed"
)

// Holding is one CUSIP of the effective holdings. LateDisclosed says all its rows come from NEW HOLDINGS
// supplements. Weight is Value over the V of the quarter.
type Holding struct {
	CUSIP         string
	Issuer        string
	Shares        int64
	ValueUSD      int64
	Weight        string
	LateDisclosed bool
}

// Change is one company of a comparable quarter. Key is the first six characters of the CUSIP, or the full CUSIP of
// a trust or fund. CUSIPs are those held in either quarter, ascending. Weight is the weight in this quarter and T
// the share of the portfolio that was moved, positive for buying.
type Change struct {
	Key    string
	Issuer string
	CUSIPs []string
	Action Action
	T      string
	Weight string
	Reason Reason
}

// QuarterResult is one quarter. V is the value of the holdings that count. Changes, A, M and State are set only for
// an ok quarter; M is "" when State is unavailable. Holdings are by CUSIP; Changes by the size of T, then Key.
type QuarterResult struct {
	Period   contracts.Day
	Status   Status
	V        int64
	Holdings []Holding
	Changes  []Change
	A        string
	M        string
	State    State
}

// Result has one QuarterResult per input quarter, in input order. Ratios are decimal text of 6 places, half-even.
type Result struct {
	Version  string
	Quarters []QuarterResult
}

// Func computes the changes. It is pure: no I/O, no clock, exact arithmetic. An error is a contracts.TypedError of
// kind Permanent and means the input or the Params are not valid.
type Func func(Input, Params) (Result, error)
