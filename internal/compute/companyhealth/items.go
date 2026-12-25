package companyhealth

import (
	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

const reasonFinancial = "financial_sic"

var (
	one = decimal.NewFromInt(1)
	two = decimal.NewFromInt(2)
)

func (c company) priceWithinFairTop() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemPriceFairTop)
	price, top := k.price(), k.input("fair_top", c.in.FairTop)
	return k.judge(price.LessThanOrEqual(top), companyhealthapi.RuleAtMost, price.String(),
		companyhealthapi.Figure{Name: "fair_top", Period: current, Value: top.String()})
}

func (c company) fcfYield() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemFCFYield)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	flow, count := k.sum(freeCash), k.base(shares.name, k.cell(0, shares))
	price, treasury := k.price(), k.read("treasury_yield_10y", c.in.TreasuryYield)
	value := price.Mul(count)
	return k.judge(flow.GreaterThanOrEqual(treasury.Mul(value)), companyhealthapi.RuleAtLeast, ratio(flow, value),
		companyhealthapi.Figure{Name: "treasury_yield_10y", Period: current, Value: treasury.String()})
}

func (c company) neutralValue() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemNeutralValue)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	neutral, price := k.input("neutral_value", c.in.NeutralValue), k.price()
	return k.judge(neutral.GreaterThanOrEqual(price), companyhealthapi.RuleAtLeast, neutral.String(),
		companyhealthapi.Figure{Name: "price", Period: current, Value: price.String()})
}

func (c company) revenueGrowth() companyhealthapi.Item {
	return c.yearOnYear(c.check(companyhealthapi.ItemRevenueGrowth), revenue)
}

func (c company) netIncomeGrowth() companyhealthapi.Item {
	return c.yearOnYear(c.check(companyhealthapi.ItemNetIncomeGrowth), netIncome)
}

// yearOnYear is the newest quarter over the same quarter of last year.
func (c company) yearOnYear(k *check, col column) companyhealthapi.Item {
	now, old := k.cell(0, col), k.base(col.name, k.cell(year, col))
	return k.judge(now.GreaterThan(old.Mul(one.Add(growthLine))), companyhealthapi.RuleAbove,
		ratio(now.Sub(old), old), passLine(growthLine))
}

func (c company) revenueSequential() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemRevenueSequential)
	up := true
	for i := range year {
		up = k.cell(i, revenue).GreaterThan(k.cell(i+1, revenue)) && up
	}
	return k.judge(up, companyhealthapi.RuleAbove, "", companyhealthapi.Figure{Name: "previous_quarter"})
}

func (c company) revenueAccelerates() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemRevenueAccelerates)
	now, old := k.cell(0, revenue), k.base(revenue.name, k.cell(year, revenue))
	before, beforeOld := k.cell(1, revenue), k.base(revenue.name, k.cell(year+1, revenue))
	// now/old > before/beforeOld, without rounding.
	return k.judge(now.Mul(beforeOld).GreaterThan(before.Mul(old)), companyhealthapi.RuleAbove,
		ratio(now.Sub(old), old),
		k.versus("revenue_yoy", 1, ratio(before.Sub(beforeOld), beforeOld)))
}

func (c company) operatingMargin() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemOperatingMargin)
	income, sales := k.cell(0, operatingIncome), k.base(revenue.name, k.cell(0, revenue))
	oldIncome, oldSales := k.cell(year, operatingIncome), k.base(revenue.name, k.cell(year, revenue))
	return k.judge(income.Mul(oldSales).GreaterThan(oldIncome.Mul(sales)), companyhealthapi.RuleAbove,
		ratio(income, sales),
		k.versus("operating_margin", year, ratio(oldIncome, oldSales)))
}

func (c company) returnOnEquity() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemReturnOnEquity)
	profit := k.sum(netIncome)
	both := k.base("equity", k.balance("equity", c.in.Equity, 0).Add(k.balance("equity", c.in.Equity, year)))
	// profit / (both/2) > line
	return k.judge(profit.Mul(two).GreaterThan(returnOnEquityLine.Mul(both)), companyhealthapi.RuleAbove,
		ratio(profit.Mul(two), both), passLine(returnOnEquityLine))
}

func (c company) cashConversion() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemCashConversion)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	flow, profit := k.sum(freeCash), k.base(netIncome.name, k.sum(netIncome))
	return k.judge(flow.GreaterThanOrEqual(profit.Mul(cashConversionLine)), companyhealthapi.RuleAtLeast,
		flow.String(),
		companyhealthapi.Figure{Name: "net_income_share", Period: k.period(0), Value: profit.Mul(cashConversionLine).String()})
}

func (c company) fcfCoversDebt() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemFCFDebt)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	flow, debt := k.sum(freeCash), k.cell(0, longTermDebt)
	return k.judge(flow.GreaterThanOrEqual(debt), companyhealthapi.RuleAtLeast, flow.String(),
		k.versus("long_term_debt", 0, debt.String()))
}

func (c company) liabilities() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemLiabilities)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	assets := k.base("total_assets", k.balance("total_assets", c.in.Assets, 0))
	equity := k.balance("equity", c.in.Equity, 0)
	owed := assets.Sub(equity)
	return k.judge(owed.LessThan(assets.Mul(liabilitiesLine)), companyhealthapi.RuleBelow,
		ratio(owed, assets), passLine(liabilitiesLine))
}

func (c company) cashCoversDebt() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemCashDebt)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	held, debt := k.cell(0, cash), k.cell(0, longTermDebt)
	return k.judge(held.GreaterThanOrEqual(debt), companyhealthapi.RuleAtLeast, held.String(),
		k.versus("long_term_debt", 0, debt.String()))
}

// currentRatio has no data: current assets and liabilities are not stored.
func (c company) currentRatio() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemCurrentRatio)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	return k.noData("not_stored")
}

func (c company) payoutCovered() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemPayoutCovered)
	if !k.industrial() {
		return k.notApplicable(reasonFinancial)
	}
	flow, paid := k.sum(freeCash), k.sum(buybacks)
	if !c.neverPaid {
		paid = paid.Add(k.sum(dividends))
	}
	return k.judge(flow.GreaterThanOrEqual(paid), companyhealthapi.RuleAtLeast, flow.String(),
		companyhealthapi.Figure{Name: "payout", Period: k.period(0), Value: paid.String()})
}

func (c company) sharesDown() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemSharesDown)
	if c.shareBasisChanged() {
		return k.noData(string(companydataapi.WhyShareBasisChanged))
	}
	now, old := k.cell(0, shares), k.cell(year, shares)
	return k.judge(now.LessThan(old), companyhealthapi.RuleBelow, now.String(),
		k.versus(shares.name, year, old.String()))
}

func (c company) dividendKept() companyhealthapi.Item {
	k := c.check(companyhealthapi.ItemDividendKept)
	if c.neverPaid {
		return k.notApplicable("never_paid_dividend")
	}
	now, old := k.cell(0, dividends), k.cell(year, dividends)
	return k.judge(now.GreaterThanOrEqual(old), companyhealthapi.RuleAtLeast, now.String(),
		k.versus(dividends.name, year, old.String()))
}
