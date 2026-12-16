package optionnotice

import (
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

func usageParams() compute.NoticeParams {
	p := DefaultParams()
	p.UsageWarn, p.UsageAct, p.UsageIdle = "0.50", "0.70", "0.10"
	return p
}

func marginIn(source string, values []compute.NoticeValue, closes []compute.NoticeClose, pos ...compute.NoticePosition) compute.NoticeInput {
	return compute.NoticeInput{Day: "2026-11-09", CaptureDay: "2026-11-09", Source: source, Positions: pos, Values: values, Closes: closes}
}

func usd(tag, v string) compute.NoticeValue {
	return compute.NoticeValue{Tag: tag, Value: v, Currency: "USD"}
}

func closeOf(sym, px string) compute.NoticeClose { return compute.NoticeClose{Symbol: sym, Price: px} }

func noticeByCode(r compute.NoticeResult, code string) (compute.Notice, bool) {
	for _, n := range r.Notices {
		if n.Code == code {
			return n, true
		}
	}
	return compute.Notice{}, false
}

func TestMarginUsageRealBelowWarn(t *testing.T) {
	t.Parallel()
	// covers: A1
	// Projected: (60000 - 600 + 1250) / 190000 = 0.3192, current 0.3158; cash is far below the put's cash need.
	in := marginIn("real", []compute.NoticeValue{usd("NetLiquidation", "190000"), usd("MaintMarginReq", "60000"), usd("TotalCashValue", "1000")},
		[]compute.NoticeClose{closeOf("AAA", "55")}, shortOpt("AAA", "2026-11-12", "50", "P", "-1"))
	r := New().Evaluate(in, usageParams())
	for _, n := range r.Notices {
		if n.Code == "cash_short" || n.Code == "margin_usage" || n.Code == "margin_idle" {
			t.Fatalf("unexpected %s: %v", n.Code, codes(r))
		}
	}
	if r.Margin == nil || r.Margin.Current != "0.3158" || r.Margin.Projected != "0.3192" || r.Margin.Source != "real" {
		t.Fatalf("margin %+v", r.Margin)
	}
}

func TestMarginUsageProjectedAct(t *testing.T) {
	t.Parallel()
	// covers: A2
	// 20 contracts K=100 close 105: option margin (0.2*105-5)*100*20 = 32000 leaves, stock margin 0.25*100*100*20 = 50000 enters.
	in := marginIn("real", []compute.NoticeValue{usd("NetLiquidation", "100000"), usd("MaintMarginReq", "60000")},
		[]compute.NoticeClose{closeOf("AAA", "105")}, shortOpt("AAA", "2026-11-12", "100", "P", "-20"))
	r := New().Evaluate(in, usageParams())
	n, ok := noticeByCode(r, "margin_usage")
	if !ok || n.Severity != "act" {
		t.Fatalf("got %v", codes(r))
	}
	for label, want := range map[string]string{"current": "0.6000", "projected": "0.7800", "warn": "0.5000", "act": "0.7000", "source": "real"} {
		if got := factOf(n, label); got != want {
			t.Errorf("%s = %q want %q", label, got, want)
		}
	}
	if _, bad := noticeByCode(r, "cash_short"); bad {
		t.Fatalf("cash_short must not be sent: %v", codes(r))
	}
}

// zeroMark gives an option a stored mark of 0, so that it adds no premium and is not listed as missing.
func zeroMark(p compute.NoticePosition) compute.NoticePosition {
	p.MarkPrice = "0"
	return p
}

func TestMarginUsageEstimate(t *testing.T) {
	t.Parallel()
	// covers: A3
	// AAA long 100 at 50: 1250; covered AAA call: 0; BBB short put K40 at 45: (9-5=4 vs 4) 4*100*2 = 800;
	// CCC naked call K60 at 55: (11-5=6 vs 5.5) 6*100 = 600. EEE put and ZZZ stock have no close.
	in := marginIn("estimate", []compute.NoticeValue{usd("NetLiquidation", "4000")},
		[]compute.NoticeClose{closeOf("AAA", "50"), closeOf("BBB", "45"), closeOf("CCC", "55")},
		stock("AAA", "100"), zeroMark(shortOpt("AAA", "2026-12-18", "55", "C", "-1")), zeroMark(shortOpt("BBB", "2026-12-18", "40", "P", "-2")),
		zeroMark(shortOpt("CCC", "2026-12-18", "60", "C", "-1")), shortOpt("EEE", "2026-12-18", "20", "P", "-1"), stock("ZZZ", "10"))
	r := New().Evaluate(in, usageParams())
	n, ok := noticeByCode(r, "margin_usage")
	if !ok || n.Severity != "warn" {
		t.Fatalf("got %v", codes(r))
	}
	if factOf(n, "source") != "estimate" || factOf(n, "current") != "0.6625" || factOf(n, "projected") != "0.6625" || factOf(n, "missing") != "EEE,ZZZ" {
		t.Fatalf("facts %v", n.Facts)
	}
	if r.Margin == nil || !r.Margin.Partial || !reflect.DeepEqual(r.Margin.Missing, []string{"EEE", "ZZZ"}) {
		t.Fatalf("margin %+v", r.Margin)
	}
}

func TestMarginUsageIdle(t *testing.T) {
	t.Parallel()
	// covers: A4
	values := []compute.NoticeValue{usd("NetLiquidation", "100000"), usd("MaintMarginReq", "5000")}
	r := New().Evaluate(marginIn("real", values, nil), usageParams())
	if n, ok := noticeByCode(r, "margin_idle"); !ok || n.Severity != "info" || factOf(n, "current") != "0.0500" {
		t.Fatalf("got %v", codes(r))
	}
	near := marginIn("real", values, []compute.NoticeClose{closeOf("AAA", "12")}, shortOpt("AAA", "2026-11-12", "10", "P", "-1"))
	if r := New().Evaluate(near, usageParams()); len(r.Notices) != 1 || r.Notices[0].Code != "expiry_near" {
		t.Fatalf("near put must silence idle: %v", codes(r))
	}
}

func TestCashShortSourceCash(t *testing.T) {
	t.Parallel()
	for _, source := range []string{"cash", ""} {
		in := marginIn(source, []compute.NoticeValue{usd("TotalCashValue", "3000"), usd("NetLiquidation", "200000"), usd("MaintMarginReq", "1000")},
			nil, shortOpt("AAA", "2026-11-12", "50", "P", "-1"))
		r := New().Evaluate(in, usageParams())
		if got := codes(r); !reflect.DeepEqual(got, []string{"cash_short:act", "expiry_near:warn"}) {
			t.Fatalf("source %q: %v", source, got)
		}
		if r.Margin != nil {
			t.Fatalf("source %q: margin %+v", source, r.Margin)
		}
	}
}

func TestMarginUsageRealWithoutValuesKeepsCashShort(t *testing.T) {
	t.Parallel()
	in := marginIn("real", []compute.NoticeValue{usd("TotalCashValue", "3000")}, nil, shortOpt("AAA", "2026-11-12", "50", "P", "-1"))
	if _, ok := noticeByCode(New().Evaluate(in, usageParams()), "cash_short"); !ok {
		t.Fatal("no margin figures: cash_short stays")
	}
}

func premiumPut(mark string) compute.NoticePosition {
	p := shortOpt("AAA", "2026-12-18", "50", "P", "-1")
	p.MarkPrice = mark
	return p
}

func estimateUsage(t *testing.T, pos compute.NoticePosition) *compute.MarginUsage {
	t.Helper()
	in := marginIn("estimate", []compute.NoticeValue{usd("NetLiquidation", "10000")}, []compute.NoticeClose{closeOf("AAA", "55")}, pos)
	r := New().Evaluate(in, usageParams())
	if r.Margin == nil {
		t.Fatal("no margin usage")
	}
	return r.Margin
}

func TestMarginEstimatePremiumIncluded(t *testing.T) {
	t.Parallel()
	// covers: A3
	// (0.2*55 - 5 + 2) * 100 = 800 of 10000.
	m := estimateUsage(t, premiumPut("2"))
	if m.Current != "0.0800" || m.Partial || len(m.Missing) != 0 {
		t.Fatalf("margin %+v", m)
	}
}

func TestMarginEstimatePremiumMissingListed(t *testing.T) {
	t.Parallel()
	// covers: A3
	// no mark counts 0: (0.2*55 - 5)*100 = 600 of 10000, and the contract is listed.
	m := estimateUsage(t, premiumPut(""))
	if m.Current != "0.0600" || !m.Partial || !reflect.DeepEqual(m.Missing, []string{"AAA 2026-12-18 50 P"}) {
		t.Fatalf("margin %+v", m)
	}
}
