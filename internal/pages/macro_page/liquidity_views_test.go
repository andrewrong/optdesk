package macro_page

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	fl "github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

func okFlow() fl.Result {
	obs := func(s string, d contracts.Day, v int64) fl.Observation {
		return fl.Observation{Series: s, Day: d, Value: v}
	}
	return fl.Result{
		Available: true, FormulaVersion: fl.FormulaVersion, ReserveChange: -48_000_000_000, Reliable: true,
		Terms: []fl.Term{
			{Name: "\u7f8e\u8054\u50a8\u8d44\u4ea7", Series: fl.WALCL, Sign: 1,
				Prev: obs(fl.WALCL, "2026-11-05", 0), Cur: obs(fl.WALCL, "2026-11-12", 0), Contribution: 20_000_000_000},
			{Name: "TGA", Series: fl.WDTGAL, Sign: -1, Prev: obs(fl.WDTGAL, "2026-11-05", 0), Cur: obs(fl.WDTGAL, "2026-11-12", 0), Contribution: -60_000_000_000},
			{Name: "\u5176\u4f59\u9006\u56de\u8d2d", Series: "WLRRAL-WLRRAFOIAL", Sign: -1,
				Prev: obs("x", "2026-11-05", 0), Cur: obs("x", "2026-11-12", 0), Contribution: 4_000_000_000},
			{Name: "\u6b8b\u5dee", Series: "residual", Sign: 1, Contribution: -12_000_000_000},
		},
		Levels: fl.Levels{
			Reserves: obs(fl.WRBWFRBL, "2026-11-12", 2_950_000_000_000),
			ONRRP:    obs(fl.RRPONTSYD, "2026-11-13", 300_000_000), ONRRPOK: true,
			BankAssets: obs(fl.TLAACBW027SBOG, "2026-11-11", 0), BankAssetsOK: true,
			ReservesOverAssets: 12.34, ReservesOverAssetsOK: true,
		},
		Sentence: "\u672c\u5468\u51c6\u5907\u91d1\u51cf\u5c11 $48bn\uff1aTGA \u589e\u52a0 $60bn" +
			"\uff0c\u7f8e\u8054\u50a8\u8d44\u4ea7\u589e\u52a0 $12bn\u3002",
	}
}

func okState() ls.Result {
	return ls.Result{State: ls.Normal, RuleVersion: "liquidity-state-v1", Evidence: []ls.Evidence{
		{Rule: "spread_above", Series: ls.SpreadName, Day: "2026-11-12", Value: "-1", Threshold: "10", Fired: false},
		{Rule: "srf_used", Series: ls.RPONTTLD, Day: "2026-11-12", Value: "0", Threshold: "0", Fired: false},
		{Rule: "calendar_seasonal", Series: ls.SpreadName, Day: "2026-11-02", Value: "6", Threshold: "10", Fired: true, Note: "month_end"},
	}}
}

func viewsConfig(v LiquidityViews) Config {
	c := liqConfig(fullResult())
	c.Views = func(context.Context, store.SeriesReader, contracts.Day) LiquidityViews { return v }
	return c
}

func validateV4(t *testing.T, b []byte) error {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "contracts", "schemas")
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for _, n := range []string{"page.macro_page.v4.json", "common.v1.json"} {
		raw, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := c.AddResource("https://optdesk.invalid/schemas/"+n, doc); err != nil {
			t.Fatal(err)
		}
	}
	s, err := c.Compile("https://optdesk.invalid/schemas/page.macro_page.v4.json")
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return s.Validate(v)
}

func buildViews(t *testing.T, v LiquidityViews) []map[string]any {
	t.Helper()
	b, err := Build(t.Context(), fakeReader{}, viewsConfig(v), "2026-11-13", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateV4(t, b); err != nil {
		t.Fatalf("schema: %v\n%s", err, b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, x := range liqBlock(m)["views"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func rowDays(v map[string]any) []any {
	var out []any
	for _, r := range v["rows"].([]any) {
		out = append(out, r.(map[string]any)["data_day"])
	}
	return out
}

func viewOf(views []map[string]any, key string) map[string]any {
	for _, v := range views {
		if v["key"] == key {
			return v
		}
	}
	return nil
}

func TestLiquidityThreeRows(t *testing.T) {
	t.Parallel()
	views := buildViews(t, LiquidityViews{Flow: okFlow(), State: okState()})
	var keys []string
	for _, v := range views {
		keys = append(keys, v["key"].(string))
	}
	if strings.Join(keys, ",") != "level,drain,tightness" {
		t.Fatalf("keys = %v", keys)
	}
	if got := rowDays(views[0]); len(got) != 3 || got[0] != "2026-11-12" || got[1] != "2026-11-13" || got[2] != "2026-11-11" {
		t.Errorf("level days = %v", got)
	}
	tight := views[2]
	if tight["state_word"] != "\u6b63\u5e38" || tight["rule_version"] != "liquidity-state-v1" {
		t.Errorf("tightness = %v", tight)
	}
}

func rowTexts(v map[string]any, field string) []any {
	var out []any
	for _, r := range v["rows"].([]any) {
		out = append(out, r.(map[string]any)[field])
	}
	return out
}

func TestLiquidityViewsChineseUnits(t *testing.T) {
	t.Parallel()
	// covers: A1
	views := buildViews(t, LiquidityViews{Flow: okFlow(), State: okState()})
	level := viewOf(views, "level")
	want := []any{"2.95\u4e07\u4ebf\u7f8e\u5143", "3\u4ebf\u7f8e\u5143", "12.3%"}
	if got := rowTexts(level, "text"); !reflect.DeepEqual(got, want) {
		t.Errorf("level texts = %v, want %v", got, want)
	}
	if got := rowTexts(level, "day_text"); !reflect.DeepEqual(got, []any{"11-12", "11-13", "11-11"}) {
		t.Errorf("level day_text = %v", got)
	}
	if got := rowDays(level); got[0] != "2026-11-12" {
		t.Errorf("data_day lost: %v", got)
	}
	const wantHead = "\u672c\u5468\u51c6\u5907\u91d1\u5468\u4e09\u65f6\u70b9(WRBWFRBL) -480\u4ebf\u7f8e\u5143\uff0c11-05\u219211-12"
	if got := viewOf(views, "drain")["headline"]; got != wantHead {
		t.Errorf("headline = %v", got)
	}
	f := okFlow()
	f.ReserveChange = 131_677_000_000
	got := viewOf(buildViews(t, LiquidityViews{Flow: f, State: okState()}), "drain")["headline"]
	if got != "\u672c\u5468\u51c6\u5907\u91d1\u5468\u4e09\u65f6\u70b9(WRBWFRBL) +1317\u4ebf\u7f8e\u5143\uff0c11-05\u219211-12" {
		t.Errorf("headline rounds to whole yi: %v", got)
	}
}

func TestLiquidityBlockTitleChinese(t *testing.T) {
	t.Parallel()
	b, err := Build(t.Context(), fakeReader{}, viewsConfig(LiquidityViews{Flow: okFlow(), State: okState()}), "2026-11-13", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["liquidity_title"] != "\u8d44\u91d1\u4e0e\u4fe1\u7528\u80cc\u666f" ||
		liqBlock(m)["background_text"] != "\u4ec5\u4f5c\u80cc\u666f\uff0c\u4e0d\u5f71\u54cd\u5356 put" || m["schema_version"] != float64(4) {
		t.Errorf("title = %v, background = %v, version = %v", m["liquidity_title"], liqBlock(m)["background_text"], m["schema_version"])
	}
}

func TestDrainRowsSortedWithBar(t *testing.T) {
	t.Parallel()
	// covers: A2
	drain := viewOf(buildViews(t, LiquidityViews{Flow: okFlow(), State: okState()}), "drain")
	wantLabels := []any{"TGA", "\u7f8e\u8054\u50a8\u8d44\u4ea7", "\u6b8b\u5dee", "\u9694\u591c\u9006\u56de\u8d2d(\u56fd\u5185)"}
	if got := rowTexts(drain, "label"); !reflect.DeepEqual(got, wantLabels) {
		t.Fatalf("labels = %v, want %v", got, wantLabels)
	}
	wantTexts := []any{"-600\u4ebf\u7f8e\u5143", "+200\u4ebf\u7f8e\u5143", "-120\u4ebf\u7f8e\u5143", "+40\u4ebf\u7f8e\u5143"}
	if got := rowTexts(drain, "text"); !reflect.DeepEqual(got, wantTexts) {
		t.Errorf("texts = %v", got)
	}
	if got := rowTexts(drain, "bar_pct"); !reflect.DeepEqual(got, []any{float64(100), float64(33), float64(20), float64(7)}) {
		t.Errorf("bar_pct = %v", got)
	}
	if got := drain["detail"].([]any); len(got) == 0 || !strings.Contains(got[0].(string), fl.FormulaVersion) {
		t.Errorf("formula version not in detail: %v", got)
	}
}

func TestTightnessSummaryAndDetail(t *testing.T) {
	t.Parallel()
	// covers: A3
	tight := viewOf(buildViews(t, LiquidityViews{Flow: okFlow(), State: okState()}), "tightness")
	if tight["text"] != "\u6b63\u5e38" || tight["state_word"] != "\u6b63\u5e38" {
		t.Errorf("state word = %v / %v", tight["text"], tight["state_word"])
	}
	const wantSummary = "SOFR \u6bd4 IORB \u4f4e 1bp\uff1b\u5e38\u5907\u56de\u8d2d\u4fbf\u5229\u7528\u91cf\u22480\uff1b" +
		"\u8fd1\u671f\u53ea\u6709\u6708\u672b\u3001\u7ed3\u7b97\u65e5\u7684\u5b63\u8282\u6027\u62ac\u5347\u3002"
	if tight["summary"] != wantSummary {
		t.Errorf("summary = %v", tight["summary"])
	}
	detail := tight["detail"].([]any)
	if len(detail) != 3 || detail[0] != "SOFR \u9ad8\u4e8e IORB \u7684\u5e45\u5ea6\u8d85\u8fc7\u9608\u503c \u5229"+
		"\u5dee 11-12\uff1a-1bp\uff0c\u9608\u503c 10bp\uff0c\u672a\u89e6\u53d1" ||
		detail[2] != "\u6708\u672b\u3001\u7ed3\u7b97\u65e5\u7684\u5b63\u8282\u6027\u62ac\u5347 \u5229"+
			"\u5dee 11-02\uff1a6bp\uff0c\u9608\u503c 10bp\uff0c\u89e6\u53d1\uff0cmonth_end" {
		t.Errorf("detail = %v", detail)
	}
	if len(tight["rows"].([]any)) != 0 {
		t.Errorf("rule evidence stays out of the main rows: %v", tight["rows"])
	}
	s := okState()
	s.State = ls.SomewhatTight
	s.Evidence[1] = ls.Evidence{Rule: "srf_used", Series: ls.RPONTTLD, Day: "2026-11-12", Value: "5000000000", Threshold: "0", Fired: true}
	s.Evidence = s.Evidence[:2]
	got := viewOf(buildViews(t, LiquidityViews{Flow: okFlow(), State: s}), "tightness")["summary"]
	if got != "SOFR \u6bd4 IORB \u4f4e 1bp\uff1b\u5e38\u5907\u56de\u8d2d\u4fbf\u5229\u6709\u7528\u91cf 50\u4ebf\u7f8e\u5143\u3002" {
		t.Errorf("fired summary = %v", got)
	}
}

func TestLiquidityRowUnavailable(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		v         LiquidityViews
		wantDrain string // reason of the drain gap, empty when it stays text
		wantTight string
	}{
		{"flow gap", LiquidityViews{
			Flow:  fl.Result{Reason: "input_gap", Gaps: []fl.Gap{{Series: fl.WDTGAL, Week: "cur", Why: "missing"}}},
			State: okState()}, "missing_input", ""},
		{"state stale", LiquidityViews{Flow: okFlow(), State: ls.Result{State: ls.Unavailable,
			Gaps: []ls.Gap{{Series: ls.SOFR, Why: "stale", Day: "2026-11-01"}}}}, "", "stale_input"},
		{"read errors", LiquidityViews{Flow: okFlow(), FlowErr: errors.New("db down"), State: okState(),
			StateErr: errors.New("calendar")}, "missing_input", "missing_input"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			views := buildViews(t, tc.v)
			for i, want := range []string{tc.wantDrain, tc.wantTight} {
				v := views[i+1]
				g, isGap := v["text"].(map[string]any)
				if (want != "") != isGap {
					t.Fatalf("row %v: text = %v, gap wanted %q", v["key"], v["text"], want)
				}
				if !isGap {
					continue
				}
				if g["reason"] != want || g["text"] == "" {
					t.Errorf("row %v: gap = %v, want reason %s", v["key"], g, want)
				}
				if v["state_word"] != nil || v["rule_version"] != nil {
					t.Errorf("row %v: a gap carries a state word: %v", v["key"], v)
				}
			}
		})
	}
}
