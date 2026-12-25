// Package companyhealthapi declares the checks of how sound one company is, from published
// statements and stored prices. Declarations only, decimal text, no clock, no I/O.
package companyhealthapi

import (
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// The states of an Item. Only StatePass and StateFail are counted.
const (
	StatePass          = "pass"
	StateFail          = "fail"
	StateNoData        = "no_data"        // Item.Reason names what is missing
	StateNotApplicable = "not_applicable" // Item.Reason says why
)

// The rules an Item compares by: its value against Item.Against.
const (
	RuleAtMost  = "at_most"  // value <= against
	RuleAtLeast = "at_least" // value >= against
	RuleAbove   = "above"    // value > against
	RuleBelow   = "below"    // value < against
)

// The keys of the aspects, in the order of Result.Aspects.
const (
	AspectValuation     = "valuation"
	AspectGrowth        = "growth"
	AspectProfitability = "profitability"
	AspectHealth        = "financial_health"
	AspectReturns       = "shareholder_returns"
)

// The keys of the items, by aspect.
const (
	ItemPriceFairTop = "price_within_fair_top"
	ItemFCFYield     = "fcf_yield_vs_treasury"
	ItemNeutralValue = "neutral_value_vs_price"

	ItemRevenueGrowth      = "revenue_yoy"
	ItemNetIncomeGrowth    = "net_income_yoy"
	ItemRevenueSequential  = "revenue_up_each_quarter"
	ItemRevenueAccelerates = "revenue_yoy_accelerates"

	ItemOperatingMargin = "operating_margin_up"
	ItemReturnOnEquity  = "return_on_equity"
	ItemCashConversion  = "fcf_vs_net_income"

	ItemFCFDebt      = "fcf_vs_long_term_debt"
	ItemLiabilities  = "liabilities_vs_assets"
	ItemCashDebt     = "cash_vs_long_term_debt"
	ItemCurrentRatio = "current_assets_vs_liabilities" // not stored yet: always no_data

	ItemPayoutCovered = "fcf_vs_payout"
	ItemSharesDown    = "diluted_shares_down"
	ItemDividendKept  = "dividend_not_lower"
)

// Balance is a balance sheet figure at one quarter end.
type Balance struct {
	PeriodEnd contracts.Day
	Value     string
}

// Input is one company. An empty text is a figure that is not there.
type Input struct {
	Quarters      []companydataapi.Quarter // newest first
	Equity        []Balance                // stockholders' equity, any order
	Assets        []Balance                // total assets, any order
	Price         string
	FairTop       string // the top of the owner's fair range
	TreasuryYield string // 10 year yield as a decimal fraction ("0.0502")
	NeutralValue  string // the neutral value per share of cashvalue
	SIC           string
}

// Figure is one number and the period it belongs to: a quarter label, two labels joined by
// ".." for a sum, or "current".
type Figure struct{ Name, Period, Value string }

// Item is one check. Value is compared with Against.Value by Rule; both are empty where the
// check has no single number. Figures are the numbers read.
type Item struct {
	Key, State, Reason string
	Rule, Value        string
	Against            Figure
	Figures            []Figure
}

// Aspect counts its items: Judged is those that pass or fail.
type Aspect struct {
	Key            string
	Passed, Judged int
	Items          []Item
}

// Result holds the five aspects.
type Result struct{ Aspects []Aspect }

// ComputeFunc forms the result. Implementation: internal/compute/companyhealth.
type ComputeFunc func(in Input) Result
