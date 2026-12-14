package macro_page

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
			{Name: "\u7f8e\u8054\u50a8\u8d44\u4ea7", Series: fl.WALCL, Sign: 1, Cur: obs(fl.WALCL, "2026-11-12", 0), Contribution: 12_000_000_000},
			{Name: "TGA", Series: fl.WDTGAL, Sign: -1, Cur: obs(fl.WDTGAL, "2026-11-12", 0), Contribution: -60_000_000_000},
		},
		Levels: fl.Levels{
			Reserves: obs(fl.WRBWFRBL, "2026-11-12", 2_950_000_000_000),
			ONRRP:    obs(fl.RRPONTSYD, "2026-11-13", 300_000_000), ONRRPOK: true,
			BankAssets: obs(fl.TLAACBW027SBOG, "2026-11-11", 0), BankAssetsOK: true,
			ReservesOverAssets: 12.34, ReservesOverAssetsOK: true,
		},
		Sentence: "\u672c\u5468\u51c6\u5907\u91d1\u51cf\u5c11 $48bn\uff1aTGA \u589e\u52a0 $60bn\uff0c\u7f8e\u8054\u50a8\u8d44\u4ea7\u589e\u52a0 $12bn\u3002",
	}
}

func okState() ls.Result {
	return ls.Result{State: ls.Normal, RuleVersion: "liquidity-state-v1", Evidence: []ls.Evidence{
		{Rule: "spread", Series: ls.SpreadName, Day: "2026-11-12", Value: "2.0", Threshold: "10", Fired: false},
	}}
}

func viewsConfig(v LiquidityViews) Config {
	c := liqConfig(fullResult())
	c.Views = func(context.Context, store.SeriesReader, contracts.Day) LiquidityViews { return v }
	return c
}

func validateV3(t *testing.T, b []byte) error {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "contracts", "schemas")
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for _, n := range []string{"page.macro_page.v3.json", "common.v1.json"} {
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
	s, err := c.Compile("https://optdesk.invalid/schemas/page.macro_page.v3.json")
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
	if err := validateV3(t, b); err != nil {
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

func TestLiquidityThreeRows(t *testing.T) {
	t.Parallel()
	// covers: A1
	views := buildViews(t, LiquidityViews{Flow: okFlow(), State: okState()})
	var keys []string
	for _, v := range views {
		keys = append(keys, v["key"].(string))
	}
	if strings.Join(keys, ",") != "level,drain,tightness" {
		t.Fatalf("keys = %v", keys)
	}
	level, drain, tight := views[0], views[1], views[2]
	const wantLevel = "\u51c6\u5907\u91d1 $2.95tn\uff082026-11-12\uff09" +
		"\uff1bON RRP $0.3bn\uff082026-11-13\uff09" +
		"\uff1b\u51c6\u5907\u91d1/\u94f6\u884c\u603b\u8d44\u4ea7 12.34%\uff082026-11-11\uff09\u3002"
	if got := level["text"]; got != wantLevel {
		t.Errorf("level text = %v", got)
	}
	if got := rowDays(level); len(got) != 3 || got[0] != "2026-11-12" || got[1] != "2026-11-13" || got[2] != "2026-11-11" {
		t.Errorf("level days = %v", got)
	}
	if drain["text"] != okFlow().Sentence {
		t.Errorf("drain text = %v", drain["text"])
	}
	if tight["text"] != "\u6b63\u5e38" || tight["state_word"] != "\u6b63\u5e38" || tight["rule_version"] != "liquidity-state-v1" {
		t.Errorf("tightness = %v", tight)
	}
	if got := rowDays(tight); len(got) != 1 || got[0] != "2026-11-12" {
		t.Errorf("tightness evidence days = %v", got)
	}
}

func TestLiquidityRowUnavailable(t *testing.T) {
	t.Parallel()
	// covers: A2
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
