package optiontier

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
)

// marginParams are the two usage lines the page passes.
func marginParams(f fixture) optiontierapi.Params {
	p := f.Params
	p.UsageWarn, p.UsageAct = "0.50", "0.70"
	return p
}

// judgeMargin judges the base row with one margin account of NLV 100000 and the given maintenance margin.
// The base row (spot 96.50, strike 90.00, bid 0.94, multiplier 100) adds (max(0.2x96.50-6.50, 0.1x90)+0.94)x100 = 1374.
func judgeMargin(t *testing.T, source, maint string, cash ...optiontierapi.AccountCash) optiontierapi.Verdict {
	t.Helper()
	f := load(t)
	in := optiontierapi.Input{Day: "2026-11-17", Params: marginParams(f), Rows: []optiontierapi.Row{f.Base}, Accounts: cash,
		Margins: []optiontierapi.AccountMargin{{Alias: "main", Source: source, NLV: "100000", Maint: maint}}}
	res, err := New(&fakeEvaluator{}).Judge(in)
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	return res.Verdicts[0]
}

// covers: A1
func TestMarginFitsUnderWarn(t *testing.T) {
	t.Parallel()
	// 40000 + 1374 = 41374 of 100000 is 0.4137; 48626 + 1374 = 50000 is exactly 0.50 and still enough.
	for _, maint := range []string{"40000", "48626"} {
		v := judgeMargin(t, "real", maint)
		if v.Funds != "margin_ok" || v.FitAlias != "main" || has(v.Badges, "cash_short") || has(v.Badges, "margin_high") || has(v.Badges, "margin_short") {
			t.Errorf("maint %s: verdict = %+v", maint, v)
		}
	}
	v := judgeMargin(t, "real", "40000")
	if len(v.Cash) != 1 {
		t.Fatalf("cells = %+v", v.Cash)
	}
	if v.Tier != "fits" || v.Cash[0].Verdict != "fits" || v.Cash[0].Usage != "0.4137" || v.Cash[0].Level != "ok" {
		t.Errorf("cell = %+v tier %s", v.Cash[0], v.Tier)
	}
}

// covers: A2
func TestMarginHighAndShort(t *testing.T) {
	t.Parallel()
	high := judgeMargin(t, "real", "60000") // 61374 of 100000
	if high.Funds != "margin_high" || high.FitAlias != "main" || !has(high.Badges, "margin_high") ||
		has(high.Badges, "margin_short") || len(high.Cash) != 1 || high.Cash[0].Verdict != "fits" {
		t.Errorf("high: %+v", high)
	}
	edge := judgeMargin(t, "real", "68626") // 70000 exactly: still high
	if edge.Funds != "margin_high" {
		t.Errorf("edge 0.70: %+v", edge)
	}
	short := judgeMargin(t, "real", "70000") // 71374 of 100000
	if short.Funds != "margin_short" || short.FitAlias != "" || !has(short.Badges, "margin_short") ||
		has(short.Badges, "cash_short") || len(short.Cash) != 1 || short.Cash[0].Verdict != "short" {
		t.Errorf("short: %+v", short)
	}
}

// covers: A3
func TestCashSourceKeepsCashRule(t *testing.T) {
	t.Parallel()
	// A cash account with 5000 free cannot cover the 9000 the strike needs: cash_short, never a margin badge.
	small := optiontierapi.AccountCash{Alias: "main", Cash: "5000.00", Currency: "USD", CaptureDay: "2026-11-16", AgeDays: 1}
	v := judgeMargin(t, "cash", "1000", small)
	if v.Funds != "cash_short" || !has(v.Badges, "cash_short") || has(v.Badges, "margin_short") || len(v.Cash) != 1 || v.Cash[0].Verdict != "short" {
		t.Errorf("cash short: %+v", v)
	}
	big := optiontierapi.AccountCash{Alias: "main", Cash: "50000.00", Currency: "USD", CaptureDay: "2026-11-16", AgeDays: 1}
	if v := judgeMargin(t, "cash", "1000", big); v.Funds != "cash_ok" || v.FitAlias != "main" || v.Tier != "fits" {
		t.Errorf("cash fits: %+v", v)
	}
}
