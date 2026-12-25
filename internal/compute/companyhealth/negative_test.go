package companyhealth_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

// covers: A4
func TestCompanyHealthNegativeBase(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"0", "-5000000000"} {
		in := nvda(t)
		in.Quarters[4].NetIncome = val(base)
		res := companyhealth.Compute(in)
		if got := item(t, res, "net_income_yoy"); got.State != "no_data" || got.Reason == "" {
			t.Errorf("base %s: %+v, want no_data", base, got)
		}
		if got := counts(res)["growth"]; got != [2]int{2, 3} {
			t.Errorf("base %s: growth = %v, want 2 of 3", base, got)
		}
	}
}

// Other quotients without a usable base are no data too.
func TestCompanyHealthUnusableDivisors(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		edit  func(*companyhealthapi.Input)
		items []string
	}{
		"no revenue a year ago": {func(in *companyhealthapi.Input) { in.Quarters[4].Revenue = val("0") },
			[]string{"revenue_yoy", "revenue_yoy_accelerates", "operating_margin_up"}},
		"negative equity": {func(in *companyhealthapi.Input) {
			for i := range in.Equity {
				in.Equity[i].Value = "-1"
			}
		}, []string{"return_on_equity"}},
		"no total assets": {func(in *companyhealthapi.Input) { in.Assets[0].Value = "0" },
			[]string{"liabilities_vs_assets"}},
		"no shares": {func(in *companyhealthapi.Input) { in.Quarters[0].SharesDiluted = val("0") },
			[]string{"fcf_yield_vs_treasury"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := nvda(t)
			tc.edit(&in)
			res := companyhealth.Compute(in)
			for _, key := range tc.items {
				if got := item(t, res, key); got.State != "no_data" {
					t.Errorf("%s = %+v, want no_data", key, got)
				}
			}
		})
	}
}

// A share of a net income that is not positive means nothing: a loss with cash burnt does not pass.
// covers: A2
func TestCompanyHealthLossIsNoCashConversion(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ netIncome, freeCash string }{
		"loss and cash burnt":  {"-1000", "-700"},
		"loss and cash earned": {"-1000", "700"},
		"break even":           {"0", "700"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := nvda(t)
			for i := range 4 {
				in.Quarters[i].NetIncome, in.Quarters[i].FreeCash = val(tc.netIncome), val(tc.freeCash)
			}
			res := companyhealth.Compute(in)
			got := item(t, res, "fcf_vs_net_income")
			if got.State != "no_data" || got.Reason != "non_positive_net_income" {
				t.Errorf("fcf_vs_net_income = %+v, want no_data for the net income", got)
			}
			if judged := counts(res)["profitability"][1]; judged != 2 {
				t.Errorf("profitability judged = %d, want 2", judged)
			}
		})
	}
}
