package companyhealth_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

func val(v string) companydataapi.Cell { return companydataapi.Cell{Value: v} }

// onTheLine is a company whose every compared number is exactly its line.
func onTheLine(t *testing.T) companyhealthapi.Input {
	t.Helper()
	in := nvda(t)
	in.Price, in.FairTop, in.NeutralValue, in.TreasuryYield = "100", "100", "100", "0.04"
	in.Quarters = in.Quarters[:8]
	for i := range in.Quarters {
		q := &in.Quarters[i]
		q.Revenue, q.OperatingIncome, q.NetIncome = val("100"), val("10"), val("15")
		q.FreeCash, q.Buybacks, q.Dividends = val("12"), val("9"), val("3")
		q.Cash, q.LongTermDebt = val("48"), val("48")
		q.SharesDiluted, q.EPSDiluted = val("12"), val("1")
	}
	in.Quarters[0].Revenue, in.Quarters[0].NetIncome = val("110"), val("16.5")
	in.Quarters[1].Revenue = val("110") // equal to the newest: not higher, and the same yoy
	for i := range in.Equity {
		in.Equity[i].Value = "410"
	}
	in.Assets = []companyhealthapi.Balance{{PeriodEnd: in.Quarters[0].PeriodEnd, Value: "820"}}
	return in
}

// covers: A5
func TestCompanyHealthBoundary(t *testing.T) {
	t.Parallel()
	in := onTheLine(t)
	// Four quarters of net income sum to 61.5; 15 % of an average equity of 410 is 61.5.
	// Four quarters of free cash flow sum to 48: 4 % of 100 x 12 shares, and the payout.
	res := companyhealth.Compute(in)
	for key, want := range map[string]string{
		"price_within_fair_top":   "pass", // at most
		"fcf_yield_vs_treasury":   "pass", // at least
		"neutral_value_vs_price":  "pass", // at least
		"revenue_yoy":             "fail", // above 10 %
		"net_income_yoy":          "fail", // above 10 %
		"revenue_up_each_quarter": "fail", // higher
		"revenue_yoy_accelerates": "fail", // higher
		"operating_margin_up":     "fail", // higher; 10/110 is in fact lower
		"return_on_equity":        "fail", // above 15 %
		"fcf_vs_long_term_debt":   "pass", // at least
		"liabilities_vs_assets":   "fail", // below half
		"cash_vs_long_term_debt":  "pass", // at least
		"fcf_vs_payout":           "pass", // enough
		"diluted_shares_down":     "fail", // fewer
		"dividend_not_lower":      "pass", // at least
	} {
		if got := item(t, res, key); got.State != want {
			t.Errorf("%s = %s, want %s (%+v)", key, got.State, want, got)
		}
	}
	// The 80 % line: net income 60 over four quarters against free cash flow of 48.
	for i := range in.Quarters {
		in.Quarters[i].NetIncome, in.Quarters[i].OperatingIncome = val("15"), val("10")
		in.Quarters[i].Revenue = val("100")
	}
	res = companyhealth.Compute(in)
	for key, want := range map[string]string{"fcf_vs_net_income": "pass", "operating_margin_up": "fail"} {
		if got := item(t, res, key); got.State != want {
			t.Errorf("%s = %s, want %s (%+v)", key, got.State, want, got)
		}
	}
}
