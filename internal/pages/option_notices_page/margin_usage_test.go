package option_notices_page

import (
	"context"
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/mark"
)

func usageConfig(rule compute.OptionNotices) Config {
	c := testConfig(oneCapture(), rule)
	c.Params.UsageWarn, c.Params.UsageAct, c.Params.UsageIdle = "0.50", "0.70", "0.10"
	return c
}

func TestMarginUsageTextCurrentAndProjected(t *testing.T) {
	t.Parallel()
	// covers: A6
	rule := &fakeRule{result: compute.NoticeResult{Margin: &compute.MarginUsage{Source: "real", Current: "0.3860", Projected: "0.4100"}}}
	p := buildPage(t, usageConfig(rule))
	got := p.Accounts[0].CushionText
	if got == nil || *got != "保证金占用 38.6% → 行权后 41.0%（阈值 50%/70%）" {
		t.Fatalf("text = %v", got)
	}
}

func TestMarginUsageEstimateAccountNamesDataDay(t *testing.T) {
	t.Parallel()
	// covers: A4
	rule := &fakeRule{result: compute.NoticeResult{Margin: &compute.MarginUsage{Source: "estimate", Current: "0.3860", Projected: "0.4100"}}}
	p := buildPage(t, usageConfig(rule))
	got := p.Accounts[0].CushionText
	if got == nil || *got != "保证金占用 38.6% → 行权后 41.0%（阈值 50%/70%）；估算（按 Flex 持仓，数据日 2026-11-09）" {
		t.Fatalf("text = %v", got)
	}
}

func TestMarginUsageNoticeFactsArePercentEstimateAccount(t *testing.T) {
	t.Parallel()
	// covers: A4
	rule := &fakeRule{result: compute.NoticeResult{Notices: []compute.Notice{{Code: "margin_usage", Severity: "act", Facts: []compute.NoticeFact{
		{Label: "source", Value: "estimate"}, {Label: "current", Value: "0.6000"}, {Label: "projected", Value: "0.7800"},
		{Label: "warn", Value: "0.5000"}, {Label: "act", Value: "0.7000"}, {Label: "missing", Value: "EEE"}}}}}}
	n := buildPage(t, usageConfig(rule)).Accounts[0].Notices[0]
	want := []fact{{"来源 Source", "估算（按 Flex 持仓，数据日 2026-11-09）"}, {"当前占用 Current usage", "60.0%"}, {"行权后占用 After exercise", "78.0%"},
		{"提醒阈值 Warn limit", "50.0%"}, {"处理阈值 Act limit", "70.0%"}, {"缺收盘价 No close", "EEE"}}
	if n.Title != "保证金占用偏高 Margin usage is high" || !reflect.DeepEqual(n.Facts, want) {
		t.Fatalf("title %q facts %+v", n.Title, n.Facts)
	}
}

type fakeCloses struct {
	got   []string
	close []compute.NoticeClose
}

func (f *fakeCloses) Closes(_ context.Context, symbols []string, _ contracts.Day) ([]compute.NoticeClose, error) {
	f.got = symbols
	return f.close, nil
}

func TestMarginUsageRuleInputCarriesSourceAndCloses(t *testing.T) {
	t.Parallel()
	// covers: A7
	a := fakeAccount{positions: map[string][]store.Position{"main/2026-11-09": {stock("ACME"), shortPut("BETA", "2026-11-20"), stock("ACME")}}}
	rule := &fakeRule{}
	c := testConfig(a, rule)
	closes := &fakeCloses{close: []compute.NoticeClose{{Symbol: "ACME", Price: "50"}}}
	c.Closes, c.Sources = closes, map[string]string{"main": "estimate"}
	buildPage(t, c)
	if len(rule.inputs) == 0 || rule.inputs[0].Source != "estimate" || !reflect.DeepEqual(rule.inputs[0].Closes, closes.close) {
		t.Fatalf("input %+v", rule.inputs)
	}
	if !reflect.DeepEqual(closes.got, []string{"ACME", "BETA"}) {
		t.Fatalf("symbols %v", closes.got)
	}
	if len(rule.inputs) > 1 && rule.inputs[1].Source != "" {
		t.Fatalf("an alias with no source: %q", rule.inputs[1].Source)
	}
}

type fakeMarks struct {
	rows map[string][]mark.PositionMark
}

func (f fakeMarks) Marks(_ context.Context, alias, day string) ([]mark.PositionMark, error) {
	return f.rows[alias+"/"+day], nil
}

func TestMarginUsageRuleInputCarriesMarkPrice(t *testing.T) {
	t.Parallel()
	// covers: A3
	put := shortPut("BETA", "2026-11-20")
	put.ConID = 77
	a := fakeAccount{positions: map[string][]store.Position{"main/2026-11-09": {put}}}
	rule := &fakeRule{}
	c := testConfig(a, rule)
	c.Sources = map[string]string{"main": "estimate"}
	c.Marks = fakeMarks{rows: map[string][]mark.PositionMark{"main/2026-11-09": {{ConID: 77, Price: "1.25", Status: "ok"}, {ConID: 78, Price: "9"}}}}
	buildPage(t, c)
	if len(rule.inputs) == 0 || len(rule.inputs[0].Positions) != 1 || rule.inputs[0].Positions[0].MarkPrice != "1.25" {
		t.Fatalf("input %+v", rule.inputs)
	}
}
