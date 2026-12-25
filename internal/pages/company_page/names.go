package company_page

import "github.com/andrewrong/optdesk/internal/compute/companyhealthapi"

var currencyNames = map[string]string{"USD": curUSD, "JPY": curJPY, "HKD": curHKD, "CNY": curCNY}

var aspectNames = map[string]string{
	companyhealthapi.AspectValuation: aspectValuation, companyhealthapi.AspectGrowth: aspectGrowth,
	companyhealthapi.AspectProfitability: aspectProfitability, companyhealthapi.AspectHealth: aspectHealth,
	companyhealthapi.AspectReturns: aspectReturns,
}

var itemNames = map[string]string{
	companyhealthapi.ItemPriceFairTop: itemPriceFairTop, companyhealthapi.ItemFCFYield: itemFCFYield,
	companyhealthapi.ItemNeutralValue: itemNeutralValue, companyhealthapi.ItemRevenueGrowth: itemRevenueGrowth,
	companyhealthapi.ItemNetIncomeGrowth: itemNetIncomeGrowth, companyhealthapi.ItemRevenueSequential: itemRevenueSequential,
	companyhealthapi.ItemRevenueAccelerates: itemRevenueAccelerates, companyhealthapi.ItemOperatingMargin: itemOperatingMargin,
	companyhealthapi.ItemReturnOnEquity: itemReturnOnEquity, companyhealthapi.ItemCashConversion: itemCashConversion,
	companyhealthapi.ItemFCFDebt: itemFCFDebt, companyhealthapi.ItemLiabilities: itemLiabilities,
	companyhealthapi.ItemCashDebt: itemCashDebt, companyhealthapi.ItemCurrentRatio: itemCurrentRatio,
	companyhealthapi.ItemPayoutCovered: itemPayoutCovered, companyhealthapi.ItemSharesDown: itemSharesDown,
	companyhealthapi.ItemDividendKept: itemDividendKept,
}

// missingNames says in words what a no_data reason lacks.
var missingNames = map[string]string{
	"price": lackPrice, "fair_top": lackFairTop, "treasury_yield_10y": lackTreasuryYield10y, "neutral_value": lackNeutralValue,
	"sic": lackSic, "quarters": lackQuarters, "revenue": lackRevenue, "net_income": lackNetIncome, "operating_income": lackOperatingIncome,
	"free_cash": lackFreeCash, "buybacks": lackBuybacks, "dividends": lackDividends, "cash": lackCash, "long_term_debt": lackLongTermDebt,
	"shares_diluted": lackSharesDiluted, "equity": lackEquity, "total_assets": lackTotalAssets,
	"share_basis_changed": lackShareBasisChanged, "non_positive_revenue": lackNonPositiveRevenue,
	"non_positive_net_income": lackNonPositiveNetIncome, "non_positive_equity": lackNonPositiveEquity,
	"non_positive_total_assets": lackNonPositiveTotalAssets, "non_positive_shares_diluted": lackNonPositiveSharesDiluted,
}

var cashReasons = map[string]string{
	"financial_sic": cashWhyFinancialSic, "non_positive_fcf": cashWhyNonPositiveFcf,
	"too_few_quarters": cashWhyTooFewQuarters, "missing_cell": cashWhyMissingCell, "share_basis_changed": cashWhyShareBasisChanged,
	"bad_price": cashWhyBadPrice, "bad_params": cashWhyBadParams,
}

var peReasons = map[string]string{
	"no_price": peWhyNoPrice, "price_stale": peWhyPriceStale, "no_shares": peWhyNoShares, "no_income": peWhyNoIncome,
	"no_annual": peWhyNoAnnual, "ttm_piece_missing": peWhyTtmPieceMissing, "loss": peWhyLoss,
	"non_usd": peWhyNonUsd, "share_count_jump": peWhyShareCountJump, "share_count_mismatch": peWhyShareCountMismatch,
	"shares_stale": peWhySharesStale, "not_a_company": peWhyNotACompany, "share_count_implausible": peWhyShareCountImplausible,
}
