package companyhealth

import "github.com/shopspring/decimal"

// The pass lines, the one place of them (owner saw the design, may change them).
var (
	growthLine         = decimal.RequireFromString("0.10") // revenue and net income year on year: above
	returnOnEquityLine = decimal.RequireFromString("0.15") // above
	cashConversionLine = decimal.RequireFromString("0.80") // free cash flow over net income: at least
	liabilitiesLine    = decimal.RequireFromString("0.50") // liabilities over total assets: below
	shareJumpLine      = decimal.RequireFromString("0.5")  // successive share counts further apart: another basis
)

// The SIC range of the financial industry, both ends in.
const (
	financialSICFrom = 6000
	financialSICTo   = 6799
)
