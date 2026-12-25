package companyhealth_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

var gone = companydataapi.Cell{Missing: true, Why: companydataapi.WhyNoFact}

// covers: A2
func TestCompanyHealthMissingNotCounted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		edit   func(*companyhealthapi.Input)
		items  []string
		aspect string
		judged int
	}{
		"fair top": {func(in *companyhealthapi.Input) { in.FairTop = "" },
			[]string{"price_within_fair_top"}, "valuation", 2},
		"price": {func(in *companyhealthapi.Input) { in.Price = "" },
			[]string{"price_within_fair_top", "fcf_yield_vs_treasury", "neutral_value_vs_price"}, "valuation", 0},
		"treasury": {func(in *companyhealthapi.Input) { in.TreasuryYield = "" },
			[]string{"fcf_yield_vs_treasury"}, "valuation", 2},
		"neutral value": {func(in *companyhealthapi.Input) { in.NeutralValue = "" },
			[]string{"neutral_value_vs_price"}, "valuation", 2},
		// The newest quarter of a fiscal year end carries no share count in the sample.
		"fourth quarter newest": {func(in *companyhealthapi.Input) { in.Quarters = in.Quarters[3:] },
			[]string{"fcf_yield_vs_treasury"}, "valuation", 2},
		"free cash of one quarter": {func(in *companyhealthapi.Input) { in.Quarters[2].FreeCash = gone },
			[]string{"fcf_vs_net_income"}, "profitability", 2},
		"five quarters only": {func(in *companyhealthapi.Input) { in.Quarters = in.Quarters[:5] },
			[]string{"revenue_yoy_accelerates"}, "growth", 3},
		"a quarter left out": {func(in *companyhealthapi.Input) {
			in.Quarters = append(in.Quarters[:3:3], in.Quarters[4:]...)
		}, []string{"revenue_yoy", "net_income_yoy", "revenue_up_each_quarter", "revenue_yoy_accelerates"}, "growth", 0},
		"equity a year ago": {func(in *companyhealthapi.Input) { in.Equity = in.Equity[:4] },
			[]string{"return_on_equity"}, "profitability", 2},
		"total assets": {func(in *companyhealthapi.Input) { in.Assets = nil },
			[]string{"liabilities_vs_assets", "current_assets_vs_liabilities"}, "financial_health", 2},
		"long term debt": {func(in *companyhealthapi.Input) { in.Quarters[0].LongTermDebt = gone },
			[]string{"fcf_vs_long_term_debt", "cash_vs_long_term_debt"}, "financial_health", 1},
		"buybacks": {func(in *companyhealthapi.Input) { in.Quarters[1].Buybacks = gone },
			[]string{"fcf_vs_payout"}, "shareholder_returns", 2},
		"a dividend of a payer": {func(in *companyhealthapi.Input) { in.Quarters[0].Dividends = gone },
			[]string{"fcf_vs_payout", "dividend_not_lower"}, "shareholder_returns", 1},
		"sic": {func(in *companyhealthapi.Input) { in.SIC = "" },
			[]string{"fcf_yield_vs_treasury", "neutral_value_vs_price", "fcf_vs_net_income", "fcf_vs_long_term_debt",
				"liabilities_vs_assets", "cash_vs_long_term_debt", "fcf_vs_payout"}, "financial_health", 0},
		"split: share basis changed": {func(in *companyhealthapi.Input) {
			in.Quarters[4].SharesDiluted = companydataapi.Cell{Missing: true, Why: companydataapi.WhyShareBasisChanged}
		}, []string{"diluted_shares_down"}, "shareholder_returns", 2},
		// FY2024 Q1 of the sample counts a tenth of the shares of its neighbours.
		"split: a jump of the count": {func(in *companyhealthapi.Input) { in.Quarters = in.Quarters[10:] },
			[]string{"diluted_shares_down"}, "shareholder_returns", 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := nvda(t)
			tc.edit(&in)
			res := companyhealth.Compute(in)
			for _, key := range tc.items {
				if got := item(t, res, key); got.State != "no_data" || got.Reason == "" {
					t.Errorf("%s = %s %q, want no_data with a reason", key, got.State, got.Reason)
				}
			}
			if got := counts(res)[tc.aspect][1]; got != tc.judged {
				t.Errorf("%s judged = %d, want %d", tc.aspect, got, tc.judged)
			}
		})
	}
}

// A company that never paid a dividend has no dividend to compare, and nothing to cover.
func TestCompanyHealthNeverPaidDividend(t *testing.T) {
	t.Parallel()
	in := nvda(t)
	for i := range in.Quarters {
		in.Quarters[i].Dividends = gone
	}
	res := companyhealth.Compute(in)
	if got := item(t, res, "dividend_not_lower"); got.State != "not_applicable" {
		t.Errorf("dividend = %+v", got)
	}
	if got := item(t, res, "fcf_vs_payout"); got.State != "pass" {
		t.Errorf("payout = %+v", got)
	}
}
