package cashvalue

import "github.com/andrewrong/optdesk/internal/compute/cashvalueapi"

// DefaultParams is the one place of the constants (owner, 2026-12-25).
func DefaultParams() cashvalueapi.Params {
	return cashvalueapi.Params{
		DiscountRate: "0.10", LowerRate: "0.09", HigherRate: "0.11",
		TerminalGrowth: "0.03", Years: 10,
		NeutralMin: "0.03", NeutralMax: "0.12",
		LowStep: "0.07", LowFloor: "0", HighStep: "0.08",
		SearchLow: "-0.20", SearchHigh: "1.00",
		ShareJump:        "0.5",
		FinancialSICFrom: 6000, FinancialSICTo: 6799,
		MinQuarters: 16,
	}
}
