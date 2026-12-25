package companyhealth_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
)

// covers: A3
func TestCompanyHealthFinancialNotApplicable(t *testing.T) {
	t.Parallel()
	for _, sic := range []string{"6000", "6022", "6799"} {
		in := nvda(t)
		in.SIC = sic
		res := companyhealth.Compute(in)
		for _, key := range []string{
			"fcf_yield_vs_treasury", "neutral_value_vs_price", "fcf_vs_net_income", "fcf_vs_long_term_debt",
			"liabilities_vs_assets", "cash_vs_long_term_debt", "current_assets_vs_liabilities", "fcf_vs_payout",
		} {
			if got := item(t, res, key); got.State != "not_applicable" || got.Reason == "" {
				t.Errorf("sic %s: %s = %s %q, want not_applicable", sic, key, got.State, got.Reason)
			}
		}
		for aspect, want := range map[string]int{"valuation": 1, "profitability": 2, "financial_health": 0, "shareholder_returns": 2} {
			if got := counts(res)[aspect][1]; got != want {
				t.Errorf("sic %s: %s judged = %d, want %d", sic, aspect, got, want)
			}
		}
	}
}
