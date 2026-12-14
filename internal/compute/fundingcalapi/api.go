// Package fundingcalapi declares the funding calendar: the labels a day carries for the seasonal
// jumps of money-market funding (month, quarter and year end, tax days, Treasury coupon
// settlement). Declarations only: no function body. The one implementation is
// internal/compute/fundingcal.Labels.
package fundingcalapi

import "github.com/andrewrong/optdesk/internal/contracts"

// Label names one funding calendar tag. A base label says the day is the date itself (after the
// shift to a business day); "near_" + base says the day is within the configured number of
// business days before or after such a date.
type Label string

// The base labels.
const (
	MonthEnd           Label = "month_end"
	QuarterEnd         Label = "quarter_end"
	YearEnd            Label = "year_end"
	TaxDay             Label = "tax_day"
	TreasurySettlement Label = "treasury_settlement"
)

// NearPrefix starts the near label of a base label.
const NearPrefix = "near_"

// IsBusinessDay says whether a day is a business day; its one source is the XNYS session calendar
// of the scheduler. It must answer for every day within a month of the day asked about.
type IsBusinessDay func(day contracts.Day) bool

// Func returns the labels of a day, sorted ascending; empty for an ordinary day. The error is
// set when the day is not a valid day or the business-day source has no business day in reach.
type Func func(day contracts.Day, isBD IsBusinessDay) ([]Label, error)
