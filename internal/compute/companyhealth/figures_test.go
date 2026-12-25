package companyhealth_test

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companyhealth"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

type figure = companyhealthapi.Figure

// covers: A6
func TestCompanyHealthItemsCarryFigures(t *testing.T) {
	t.Parallel()
	res := companyhealth.Compute(nvda(t))
	const ttm = "FY2026 Q4..FY2027 Q3"
	for _, tc := range []struct {
		key, rule, value string
		against          figure
		figures          []figure
	}{
		{"price_within_fair_top", "at_most", "141.83", figure{Name: "fair_top", Period: "current", Value: "169.46"},
			[]figure{{Name: "price", Period: "current", Value: "141.83"}, {Name: "fair_top", Period: "current", Value: "169.46"}}},
		// 148723000000 / (141.83 x 24186000000)
		{"fcf_yield_vs_treasury", "at_least", "0.0434", figure{Name: "treasury_yield_10y", Period: "current", Value: "0.0502"},
			[]figure{{Name: "free_cash", Period: ttm, Value: "148723000000"},
				{Name: "shares_diluted", Period: "FY2027 Q3", Value: "24186000000"}}},
		{"neutral_value_vs_price", "at_least", "130.3", figure{Name: "price", Period: "current", Value: "141.83"},
			[]figure{{Name: "neutral_value", Period: "current", Value: "130.3"}}},
		{"revenue_yoy", "above", "1.0321", figure{Name: "pass_line", Value: "0.1"},
			[]figure{{Name: "revenue", Period: "FY2027 Q3", Value: "115844000000"},
				{Name: "revenue", Period: "FY2026 Q3", Value: "57006000000"}}},
		{"revenue_yoy_accelerates", "above", "1.0321", figure{Name: "revenue_yoy", Period: "FY2027 Q2", Value: "1.0585"},
			[]figure{{Name: "revenue", Period: "FY2026 Q2", Value: "46743000000"}}},
		{"revenue_up_each_quarter", "above", "", figure{Name: "previous_quarter"},
			[]figure{{Name: "revenue", Period: "FY2027 Q3", Value: "115844000000"},
				{Name: "revenue", Period: "FY2026 Q3", Value: "57006000000"}}},
		{"operating_margin_up", "above", "0.6692", figure{Name: "operating_margin", Period: "FY2026 Q3", Value: "0.6317"},
			[]figure{{Name: "operating_income", Period: "FY2027 Q3", Value: "77520000000"}}},
		{"return_on_equity", "above", "1.1736", figure{Name: "pass_line", Value: "0.15"},
			[]figure{{Name: "net_income", Period: ttm, Value: "226256000000"},
				{Name: "equity", Period: "FY2027 Q3", Value: "266666000000"},
				{Name: "equity", Period: "FY2026 Q3", Value: "118897000000"}}},
		{"fcf_vs_payout", "at_least", "148723000000", figure{Name: "payout", Period: ttm, Value: "77466000000"},
			[]figure{{Name: "buybacks", Period: ttm, Value: "64981000000"}, {Name: "dividends", Period: ttm, Value: "12485000000"}}},
		{"dividend_not_lower", "at_least", "6000000000", figure{Name: "dividends", Period: "FY2026 Q3", Value: "243000000"},
			[]figure{{Name: "dividends", Period: "FY2027 Q3", Value: "6000000000"}}},
	} {
		got := item(t, res, tc.key)
		if got.Rule != tc.rule || got.Value != tc.value || got.Against != tc.against {
			t.Errorf("%s: %s %s %+v, want %s %s %+v", tc.key, got.Value, got.Rule, got.Against, tc.value, tc.rule, tc.against)
		}
		for _, f := range tc.figures {
			if !slices.Contains(got.Figures, f) {
				t.Errorf("%s: no figure %+v in %+v", tc.key, f, got.Figures)
			}
		}
	}
	// Every judged item names its comparison, and every figure its period.
	for _, a := range res.Aspects {
		for _, it := range a.Items {
			if it.State == "pass" || it.State == "fail" {
				if it.Against.Name == "" || len(it.Figures) == 0 {
					t.Errorf("%s: %+v", it.Key, it)
				}
				for _, f := range it.Figures {
					if f.Name == "" || f.Period == "" || f.Value == "" {
						t.Errorf("%s: figure %+v", it.Key, f)
					}
				}
			}
		}
	}
}
