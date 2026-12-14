// Package liquiditystateapi declares the tightness state of money-market funding (充裕 / 正常 /
// 偏紧 / 紧 / 不可用) and the function that computes it from funding prices, with the evidence of
// every rule. Declarations only: no function body. The one implementation is
// internal/compute/liquiditystate.Evaluate. Design: docs/design/liquidity-view.md (Revision 2).
// The state is background only: no put decision and no option page imports this package.
package liquiditystateapi

import (
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/fundingcalapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// State is the tightness word.
type State string

// The states.
const (
	Ample         State = "充裕"
	Normal        State = "正常"
	SomewhatTight State = "偏紧"
	Tight         State = "紧"
	Unavailable   State = "不可用"
)

// The series of the state. Rates are in percent, money in whole USD, as the store holds them.
const (
	SOFR       = "SOFR"
	SOFR99     = "SOFR99" // accepted, shown by no rule of the first version
	IORB       = "IORB"
	DFF        = "DFF"
	DFEDTARU   = "DFEDTARU" // upper limit of the target range
	RPONTTLD   = "RPONTTLD" // standing repo facility usage
	RRPONTSYD  = "RRPONTSYD"
	SpreadName = "SOFR-IORB" // the series name of a spread evidence, in basis points
)

// Required are the series whose absence or staleness makes the state Unavailable.
var Required = []string{SOFR, IORB, DFF, DFEDTARU, RPONTTLD, RRPONTSYD}

// LabelsFunc returns the funding calendar labels of a day (fundingcal.Labels bound to a rule file
// and a business-day source).
type LabelsFunc func(day contracts.Day) ([]fundingcalapi.Label, error)

// Input is everything the state needs. Day is the as-of day. Series holds each series ascending
// by day. BusinessDays are the business days (XNYS sessions), ascending, covering at least the
// last 200 calendar days up to Day. A non-calendar day is a business day with no label.
type Input struct {
	Day          contracts.Day
	Series       map[string]compute.Series
	BusinessDays []contracts.Day
	Labels       LabelsFunc
}

// Gap names a required input that blocks the state. Why is "missing" or "stale"; Day is the
// newest observation day when stale.
type Gap struct {
	Series string
	Why    string
	Day    contracts.Day
}

// Evidence is one evaluated rule input: the rule id, the series, the observation day, the value
// and the threshold as text, and whether the rule fired on it. Note carries calendar labels.
type Evidence struct {
	Rule      string
	Series    string
	Day       contracts.Day
	Value     string
	Threshold string
	Fired     bool
	Note      string
}

// Result is the state. When State is Unavailable, Gaps says which series and Evidence is empty.
// Evidence lists every rule evaluated, fired or not, so the state can be checked by hand.
type Result struct {
	State       State
	RuleVersion string
	Gaps        []Gap
	Evidence    []Evidence
}

// Func computes the state; internal/compute/liquiditystate.Evaluate is its one implementation.
// The error is set only for an unreadable rule table or a failing calendar.
type Func func(in Input) (Result, error)
