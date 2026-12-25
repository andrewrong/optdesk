// Package companyhealth checks how sound one company is, item by item. Pure: exact
// decimals, no clock, no I/O.
package companyhealth

import (
	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

var _ companyhealthapi.ComputeFunc = Compute

// Compute implements companyhealthapi.ComputeFunc.
func Compute(in companyhealthapi.Input) companyhealthapi.Result {
	c := newCompany(in)
	return companyhealthapi.Result{Aspects: []companyhealthapi.Aspect{
		aspect(companyhealthapi.AspectValuation, c.priceWithinFairTop(), c.fcfYield(), c.neutralValue()),
		aspect(companyhealthapi.AspectGrowth, c.revenueGrowth(), c.netIncomeGrowth(), c.revenueSequential(), c.revenueAccelerates()),
		aspect(companyhealthapi.AspectProfitability, c.operatingMargin(), c.returnOnEquity(), c.cashConversion()),
		aspect(companyhealthapi.AspectHealth, c.fcfCoversDebt(), c.liabilities(), c.cashCoversDebt(), c.currentRatio()),
		aspect(companyhealthapi.AspectReturns, c.payoutCovered(), c.sharesDown(), c.dividendKept()),
	}}
}

func aspect(key string, items ...companyhealthapi.Item) companyhealthapi.Aspect {
	a := companyhealthapi.Aspect{Key: key, Items: items}
	for _, it := range items {
		switch it.State {
		case companyhealthapi.StatePass:
			a.Passed++
			a.Judged++
		case companyhealthapi.StateFail:
			a.Judged++
		}
	}
	return a
}

// column is one cell of a quarter and its name.
type column struct {
	name string
	get  func(companydataapi.Quarter) companydataapi.Cell
}

var (
	revenue         = column{"revenue", func(q companydataapi.Quarter) companydataapi.Cell { return q.Revenue }}
	netIncome       = column{"net_income", func(q companydataapi.Quarter) companydataapi.Cell { return q.NetIncome }}
	operatingIncome = column{"operating_income", func(q companydataapi.Quarter) companydataapi.Cell { return q.OperatingIncome }}
	freeCash        = column{"free_cash", func(q companydataapi.Quarter) companydataapi.Cell { return q.FreeCash }}
	buybacks        = column{"buybacks", func(q companydataapi.Quarter) companydataapi.Cell { return q.Buybacks }}
	dividends       = column{"dividends", func(q companydataapi.Quarter) companydataapi.Cell { return q.Dividends }}
	cash            = column{"cash", func(q companydataapi.Quarter) companydataapi.Cell { return q.Cash }}
	longTermDebt    = column{"long_term_debt", func(q companydataapi.Quarter) companydataapi.Cell { return q.LongTermDebt }}
	shares          = column{"shares_diluted", func(q companydataapi.Quarter) companydataapi.Cell { return q.SharesDiluted }}
)
