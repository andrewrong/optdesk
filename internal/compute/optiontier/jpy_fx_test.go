package optiontier

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func judgeFX(t *testing.T, f jpyFixture, rate string, day contracts.Day, margins []optiontierapi.AccountMargin, accts ...string) optiontierapi.Verdict {
	t.Helper()
	in := optiontierapi.Input{Day: "2026-11-17", Params: f.Params, Rows: []optiontierapi.Row{f.JPY},
		Accounts: loadAccounts(t, accts...), Margins: margins, USDJPY: rate, USDJPYDay: day}
	res, err := New(&fakeEvaluator{}).Judge(in)
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	return res.Verdicts[0]
}

// The yen row is strike 8950 x 100 = 895,000 yen; at 160 yen per dollar the obligation is $5,593.75.
// covers: A1
func TestJPYRowCashFits(t *testing.T) {
	t.Parallel()
	f := loadJPY(t)
	v := judgeFX(t, f, "160", "2026-11-17", nil, "main", "small")
	main, small := v.Cash[0], v.Cash[1]
	if main.Verdict != "fits" || main.Why != "" || main.Free != "30000" {
		t.Errorf("main = %+v, want fits with free 30000", main)
	}
	if small.Verdict != "short" || small.Why != "" {
		t.Errorf("small = %+v, want short (5000 < 5593.75)", small)
	}
	if v.Funds != optiontierapi.FundsCashOK || v.FitAlias != "main" {
		t.Errorf("funds = %q alias %q", v.Funds, v.FitAlias)
	}
}

// covers: A1
func TestJPYRowMarginFits(t *testing.T) {
	t.Parallel()
	f := loadJPY(t)
	f.Params.UsageWarn, f.Params.UsageAct = "0.50", "0.70"
	margins := []optiontierapi.AccountMargin{{Alias: "main", Source: optiontierapi.SourceReal, NLV: "100000", Maint: "20000"}}
	v := judgeFX(t, f, "160", "2026-11-17", margins, "main")
	// Reg T in dollars: spot 59.375, strike 55.9375, bid 0.375; max(11.875-3.4375, 5.59375)+0.375 = 8.8125 x 100.
	c := v.Cash[0]
	if c.Verdict != "fits" || c.Level != "ok" || c.Usage != "0.2088" || c.Why != "" {
		t.Errorf("cell = %+v, want fits ok usage 0.2088", c)
	}
	if v.Funds != optiontierapi.FundsMarginOK {
		t.Errorf("funds = %q", v.Funds)
	}
}

// covers: A2
func TestJPYRowNoFX(t *testing.T) {
	t.Parallel()
	f := loadJPY(t)
	cases := []struct {
		name, rate string
		day        contracts.Day
	}{
		{"missing", "", ""},
		{"unreadable", "abc", "2026-11-17"},
		{"zero", "0", "2026-11-17"},
		{"stale", "160", "2026-11-11"}, // 6 days before
	}
	for _, c := range cases {
		v := judgeFX(t, f, c.rate, c.day, nil, "main")
		cell := v.Cash[0]
		if cell.Verdict != "unknown" || cell.Why != "no_fx" || cell.Free != "" {
			t.Errorf("%s: cell = %+v, want unknown no_fx", c.name, cell)
		}
		if v.Funds != optiontierapi.FundsUnknown {
			t.Errorf("%s: funds = %q", c.name, v.Funds)
		}
	}
	// Five days old is still current.
	if v := judgeFX(t, f, "160", "2026-11-12", nil, "main"); v.Cash[0].Verdict != "fits" {
		t.Errorf("5 days old: %+v", v.Cash[0])
	}
}

// With a usable USDJPY the funds verdict is the dollar one: the yen marks are no reason to look again.
// covers: A1
func TestJPYMarksNotLookAtWithFX(t *testing.T) {
	t.Parallel()
	f := loadJPY(t)
	f.JPY.Marks = []string{"no_jpy_rate", "no_jpy_funds"}
	v := judgeFX(t, f, "160", "2026-11-17", nil, "main")
	if v.Tier != "fits" || has(v.Badges, "no_jpy_rate") || has(v.Badges, "no_jpy_funds") {
		t.Errorf("tier %q badges %v, want fits without yen badges", v.Tier, v.Badges)
	}
	if has(v.Infos, "no_jpy_funds") {
		t.Errorf("infos = %v, no_jpy_funds must not show", v.Infos)
	}
}

// Without a USDJPY the funds are still unchecked, so no_jpy_funds stays a look-at badge.
// covers: A2
func TestJPYFundsLookAtWithoutFX(t *testing.T) {
	t.Parallel()
	f := loadJPY(t)
	f.JPY.Marks = []string{"no_jpy_funds"}
	v := judgeFX(t, f, "", "", nil, "main")
	if v.Tier != "check" || !has(v.Badges, "no_jpy_funds") {
		t.Errorf("tier %q badges %v, want check with no_jpy_funds", v.Tier, v.Badges)
	}
}
