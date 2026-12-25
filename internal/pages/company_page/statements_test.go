package company_page_test

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestCompanyNoStatements(t *testing.T) {
	// covers: A6
	t.Parallel()
	for _, tc := range []struct {
		name, key, reason string
		quarters          []companydataapi.Quarter
	}{
		{"no quarter in the facts", "US:NVDA", "推算不出任何一个季度", []companydataapi.Quarter{}},
		{"japanese company", "JP:7203", "日本公司", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := input(t, "141.83")
			in.Key, in.Quarters = tc.key, fakeCalc{tc.quarters}
			in.Bars = func(context.Context, string, contracts.Day, contracts.Day) ([]contracts.PriceBar, error) {
				return []contracts.PriceBar{{SessionDay: sdate(t, "2026-12-24"), Close: "3000"}}, nil
			}
			d := build(t, in)
			for block, got := range map[string]string{"health": d.Health.Reason, "cash": d.Cash.Reason, "quarters": d.Quarters.Reason} {
				if !strings.Contains(got, tc.reason) {
					t.Errorf("%s reason %q", block, got)
				}
			}
			if len(d.Health.Aspects)+len(d.Cash.Rows)+len(d.Quarters.Bars) != 0 {
				t.Errorf("figures without statements: %+v %+v %+v", d.Health, d.Cash, d.Quarters)
			}
			if d.Price == nil || d.Sources == nil || d.Header == nil {
				t.Errorf("other blocks missing")
			}
			if tc.key == "JP:7203" && d.Header.PriceText != "收盘 3,000 日元，12 月 24 日" {
				t.Errorf("header %q", d.Header.PriceText)
			}
		})
	}
}
