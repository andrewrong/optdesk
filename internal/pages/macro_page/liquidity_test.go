package macro_page

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func num(v string, day contracts.Day) liquidityapi.Num { return liquidityapi.Num{Value: v, Day: day} }

func fullResult() liquidityapi.Result {
	return liquidityapi.Result{
		Reserves:   num("2950000000000", "2026-11-11"),
		RRP:        num("300000000", "2026-11-13"),
		Reserves4w: liquidityapi.Change{Num: num("48000000000", "2026-11-11"), Weeks: 4, From: "2026-10-14"},
		Reserves13w: liquidityapi.Change{Num: num("-112000000000", "2026-11-11"), Weeks: 13,
			From: "2026-08-12"},
		SOFR: num("3.92", "2026-11-12"), IORB: num("3.9", "2026-11-12"), SOFR99: num("3.98", "2026-11-12"),
		SofrIorbBP: num("2.0", "2026-11-12"),
		HighYield:  num("3.12", "2026-11-12"), InvestmentGrade: num("0.89", "2026-11-12"), Baa10Y: num("1.62", "2026-11-12"),
		HighYieldRank: liquidityapi.Rank{Num: num("41", "2026-11-12"), First: "2023-11-14", Days: 780},
		NFCI:          num("-0.46", "2026-11-06"), STLFSI4: num("-0.55", "2026-11-06"),
		ReservesOverAssets: num("12.34", "2026-11-11"),
		DiscountWindow:     num("5000000000", "2026-11-11"),
		NetLiquidity:       liquidityapi.Num{Value: "5820000000000", Day: "2026-11-05", Aux: "2026-11-03"},
	}
}

func fixedFunc(r liquidityapi.Result) liquidityapi.Func {
	return func(liquidityapi.Input) liquidityapi.Result { return r }
}

func liqConfig(r liquidityapi.Result) Config {
	c := cfg("DGS10")
	c.Liquidity = fixedFunc(r)
	return c
}

func liqBuild(t *testing.T, c Config) map[string]any {
	t.Helper()
	b, err := Build(t.Context(), fakeReader{}, c, "2026-11-13", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateV2(t, b); err != nil {
		t.Fatalf("schema: %v\n%s", err, b)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func validateV2(t *testing.T, b []byte) error {
	t.Helper()
	dir := filepath.Join("..", "..", "..", "contracts", "schemas")
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	for _, n := range []string{"page.macro_page.v2.json", "common.v1.json"} {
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
	s, err := c.Compile("https://optdesk.invalid/schemas/page.macro_page.v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return s.Validate(v)
}

func liqBlock(m map[string]any) map[string]any { return m["liquidity"].(map[string]any) }

func liqLine(m map[string]any, i int) map[string]any {
	return liqBlock(m)["lines"].([]any)[i].(map[string]any)
}

func liqTap(m map[string]any, key string) map[string]any {
	for _, x := range liqBlock(m)["taps"].([]any) {
		if x.(map[string]any)["key"] == key {
			return x.(map[string]any)
		}
	}
	return nil
}

func TestLiquidityLinesFromResult(t *testing.T) {
	t.Parallel()
	m := liqBuild(t, liqConfig(fullResult()))
	want := []string{
		"\u51c6\u5907\u91d1\u5468\u5747(WRESBAL) 2.95 \u4e07\u4ebf\u7f8e\u5143\uff08\u622a\u81f3 11-11 \u5f53\u5468\uff09\uff0c\u8fd1 4 \u5468\u589e\u52a0 480 \u4ebf\u7f8e\u5143\uff0c\u8fd1 13 \u5468\u51cf\u5c11 1120 \u4ebf\u7f8e\u5143\uff1b\u9694\u591c\u9006\u56de\u8d2d\u4f59\u989d 3.0 \u4ebf\u7f8e\u5143\uff0811-13\uff09\u3002", //nolint:lll // escaped Chinese literal
		"SOFR 3.92%\uff0811-12\uff09\uff0c\u6bd4 IORB \u9ad8 2.0 \u4e2a\u57fa\u70b9\uff0cIORB 3.90%\uff0811-12\uff09\uff1bSOFR \u7b2c 99 \u767e\u5206\u4f4d 3.98%\uff0811-12\uff09\u3002",                                                                                                                                                  //nolint:lll // escaped Chinese literal
		"\u9ad8\u6536\u76ca\u503a\u5229\u5dee 3.12%\uff0811-12\uff09\uff0c\u5904\u4e8e\u5df2\u5b58\u5386\u53f2\uff08\u81ea 2023-11-14 \u8d77\uff0c780 \u5929\uff09\u7684\u7b2c 41 \u767e\u5206\u4f4d\uff1b" + //nolint:lll // escaped Chinese literal
			"\u6295\u8d44\u7ea7\u503a\u5229\u5dee 0.89%\uff0811-12\uff09\uff1bBaa-10y \u5229\u5dee 1.62%\uff0811-12\uff09\u3002",
		"\u829d\u52a0\u54e5\u8054\u50a8\u91d1\u878d\u72b6\u51b5\u6307\u6570 -0.46\uff08\u622a\u81f3 11-06 \u5f53\u5468\uff09\uff1b" + zeroLineNFCI + "\u3002",
	}
	keys := []string{"reserves", "money_market", "credit", "conditions"}
	for i, w := range want {
		l := liqLine(m, i)
		if l["sentence"] != w || l["key"] != keys[i] {
			t.Errorf("line %d = %v, want %q", i, l, w)
		}
	}
	if m["liquidity_title"] != "\u8d44\u91d1\u4e0e\u4fe1\u7528\u80cc\u666f" {
		t.Errorf("title %v", m["liquidity_title"])
	}
	if got := liqTap(m, "stlfsi")["note"]; got != noteStlfsi {
		t.Errorf("stlfsi note %v", got)
	}
	for _, k := range []string{"reserves_over_assets", "discount_window"} {
		tp := liqTap(m, k)
		if tp["note"] != nil {
			t.Errorf("%s has a note %v", k, tp["note"])
		}
		if r := tp["rows"].([]any)[0].(map[string]any); r["data_day"] != "2026-11-11" {
			t.Errorf("%s row %v", k, r)
		}
	}
	if r := liqTap(m, "reserves_over_assets")["rows"].([]any)[0].(map[string]any); r["text"] != "12.34%" {
		t.Errorf("ratio row %v", r)
	}
	if r := liqTap(m, "discount_window")["rows"].([]any)[0].(map[string]any); r["text"] != "50.0 \u4ebf\u7f8e\u5143" {
		t.Errorf("discount row %v", r)
	}
}

func TestLiquidityNetLine(t *testing.T) {
	t.Parallel()
	m := liqBuild(t, liqConfig(fullResult()))
	tp := liqTap(m, "net_liquidity")
	rows := tp["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	r := rows[0].(map[string]any)
	if r["text"] != "5.82 \u4e07\u4ebf\u7f8e\u5143\uff0c\u5468\u4e09 11-05\uff0c\u9694\u591c\u9006\u56de\u8d2d\u53d6 11-03" || r["data_day"] != "2026-11-05" {
		t.Errorf("row %v", r)
	}
	if tp["note"] != noteNetLiquidity {
		t.Errorf("note %v", tp["note"])
	}
	for _, x := range liqBlock(m)["taps"].([]any) {
		k := x.(map[string]any)["key"]
		if k != "net_liquidity" && k != "stlfsi" && x.(map[string]any)["note"] != nil {
			t.Errorf("tap %v has a note", k)
		}
	}
}

func isGap(v any, reason string) bool {
	g, ok := v.(map[string]any)
	return ok && g["reason"] == reason && g["text"] != ""
}

func TestLiquidityGapPerFigure(t *testing.T) {
	t.Parallel()
	res := fullResult()
	res.SOFR99 = liquidityapi.Num{Reason: compute.StaleInput}
	res.DiscountWindow = liquidityapi.Num{Reason: compute.NoInput}
	m := liqBuild(t, liqConfig(res))
	if !isGap(liqLine(m, 1)["sentence"], "stale_input") {
		t.Errorf("money line %v", liqLine(m, 1))
	}
	for _, i := range []int{0, 2, 3} {
		if _, ok := liqLine(m, i)["sentence"].(string); !ok {
			t.Errorf("line %d lost: %v", i, liqLine(m, i))
		}
	}
	r := liqTap(m, "discount_window")["rows"].([]any)[0].(map[string]any)
	if !isGap(r["text"], "no_data") || r["data_day"] != nil {
		t.Errorf("discount row %v", r)
	}
	if _, ok := liqTap(m, "stlfsi")["rows"].([]any)[0].(map[string]any)["text"].(string); !ok {
		t.Error("stlfsi row lost")
	}
}

func TestLiquidityReasonMapping(t *testing.T) {
	t.Parallel()
	cases := map[compute.Reason]string{
		compute.NoInput:           "no_data",
		liquidityapi.MissingInput: "missing_input",
		compute.ShortHistory:      "missing_input",
		compute.ZeroRange:         "missing_input",
		compute.BadInput:          "missing_input",
		compute.StaleInput:        "stale_input",
	}
	for reason, want := range cases {
		t.Run(string(reason), func(t *testing.T) {
			t.Parallel()
			res := fullResult()
			res.NFCI = liquidityapi.Num{Reason: reason}
			m := liqBuild(t, liqConfig(res))
			if !isGap(liqLine(m, 3)["sentence"], want) {
				t.Errorf("line %v, want %s", liqLine(m, 3), want)
			}
			if strings.Contains(string(mustJSON(t, liqLine(m, 3))), "0.46") {
				t.Error("a number leaked")
			}
		})
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestLiquidityChangeGapWhenEitherEndMissing(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(*liquidityapi.Result)
		want   string
	}{
		{"newest end stale", func(r *liquidityapi.Result) { r.Reserves4w.Num = liquidityapi.Num{Reason: compute.StaleInput} }, "stale_input"},
		{"newest end missing", func(r *liquidityapi.Result) { r.Reserves13w.Num = liquidityapi.Num{Reason: compute.NoInput} }, "no_data"},
		{"earlier end missing", func(r *liquidityapi.Result) {
			r.Reserves4w.Num = liquidityapi.Num{Reason: liquidityapi.MissingInput}
		}, "missing_input"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := fullResult()
			tc.mutate(&res)
			m := liqBuild(t, liqConfig(res))
			s := liqLine(m, 0)["sentence"]
			if !isGap(s, tc.want) {
				t.Fatalf("line = %v, want gap %s", s, tc.want)
			}
			if strings.Contains(string(mustJSON(t, s)), "$") {
				t.Errorf("a number in %v", s)
			}
		})
	}
}

func TestLiquidityNilFuncKeepsV1(t *testing.T) {
	t.Parallel()
	r := fakeReader{points: map[string][]contracts.SeriesPoint{
		"DGS10": {pt(t, "2026-11-03", "2026-11-04", "percent", new(4.25)), pt(t, "2026-11-04", "2026-11-05", "percent", new(4.3))},
		"DGS2":  {pt(t, "2026-11-04", "2026-11-05", "percent", nil)},
	}}
	c := cfg("DGS10", "DGS2")
	c.Indicators[0].DetailHref = "/indicator/DGS10"
	c.LiquidityParams = liquidityapi.Params{DailyMaxAgeDays: 4}
	c.Net = func(_, _, _ compute.Series, _ contracts.Day) liquidityapi.Num { return liquidityapi.Num{} }
	b, err := Build(t.Context(), &recReader{inner: r}, c, "2026-11-05", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != golden {
		t.Fatalf("got\n%s\nwant\n%s", b, golden)
	}
	if got := NewPage(c).Meta.Schema; got != "page.macro_page.v1" {
		t.Fatalf("schema %q", got)
	}
}

// recReader records what is read and can fail.
type recReader struct {
	mu    sync.Mutex
	inner fakeReader
	calls map[string]contracts.Day
	fail  string
}

func (r *recReader) SeriesPoints(ctx context.Context, id string, from, to contracts.Day) ([]contracts.SeriesPoint, error) {
	r.mu.Lock()
	if r.calls == nil {
		r.calls = map[string]contracts.Day{}
	}
	r.calls[id] = from
	r.mu.Unlock()
	if id == r.fail {
		return nil, errors.New("boom")
	}
	return r.inner.SeriesPoints(ctx, id, from, to)
}

func TestLiquidityNilFuncReadsNoLiquiditySeries(t *testing.T) {
	t.Parallel()
	rr := &recReader{}
	if _, err := Build(t.Context(), rr, cfg("DGS10"), "2026-11-05", fixedAt); err != nil {
		t.Fatal(err)
	}
	if len(rr.calls) != 1 {
		t.Fatalf("reads %v, want only DGS10", rr.calls)
	}
}

func TestLiquidityFuncMakesV2(t *testing.T) {
	t.Parallel()
	var got []liquidityapi.Input
	c := cfg("DGS10")
	c.LiquidityParams = liquidityapi.Params{DailyMaxAgeDays: 4, WeeklyMaxAgeDays: 14, PercentileMinDays: 250}
	c.Net = func(_, _, _ compute.Series, _ contracts.Day) liquidityapi.Num { return liquidityapi.Num{} }
	c.Liquidity = func(in liquidityapi.Input) liquidityapi.Result {
		got = append(got, in)
		return fullResult()
	}
	rr := &recReader{inner: fakeReader{points: map[string][]contracts.SeriesPoint{
		"WRESBAL": {pt(t, "2026-11-04", "2026-11-04", "usd", new(2.9e12)), pt(t, "2026-11-04", "2026-11-20", "usd", f64(1))},
	}}}
	b, err := Build(t.Context(), rr, c, "2026-11-13", fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateV2(t, b); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("Func called %d times", len(got))
	}
	in := got[0]
	if in.Day != "2026-11-13" || in.Params != c.LiquidityParams || in.Net == nil {
		t.Errorf("input %+v", in)
	}
	if len(in.WRESBAL) != 1 || in.WRESBAL[0] != (compute.Point{Day: "2026-11-04", Value: 2.9e12}) {
		t.Errorf("WRESBAL %v", in.WRESBAL)
	}
	if len(rr.calls) != 15 { // fourteen series and the indicator
		t.Errorf("reads %v", rr.calls)
	}
	if rr.calls["BAMLH0A0HYM2"] != "2000-01-01" || rr.calls["SOFR"] != "2025-10-09" {
		t.Errorf("from days %v", rr.calls)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["schema_version"] != float64(2) || m["liquidity_title"] != "\u8d44\u91d1\u4e0e\u4fe1\u7528\u80cc\u666f" || m["liquidity"] == nil {
		t.Errorf("v2 fields missing: %v", m["schema_version"])
	}
	if m["sentence"] != sentenceLiq {
		t.Errorf("sentence %v", m["sentence"])
	}
	if NewPage(c).Meta.Schema != "page.macro_page.v2" {
		t.Error("meta is not v2")
	}
}

func TestLiquidityReadErrorFailsBuild(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"WRESBAL", "BAMLH0A0HYM2", "STLFSI4"} {
		rr := &recReader{fail: id}
		_, err := Build(t.Context(), rr, liqConfig(fullResult()), "2026-11-13", fixedAt)
		if err == nil || !strings.Contains(err.Error(), id) {
			t.Errorf("%s: err = %v", id, err)
		}
	}
}

func TestLiquidityNoScoreWords(t *testing.T) {
	t.Parallel()
	m := liqBuild(t, liqConfig(fullResult()))
	delete(m, "ease")
	b := strings.ToLower(string(mustJSON(t, m)))
	for _, w := range []string{"score", "regime", "signal", "bullish", "bearish", "looser", "green", "amber"} {
		if strings.Contains(b, w) {
			t.Errorf("the page says %q", w)
		}
	}
	if n := strings.Count(b, zeroLineNFCI); n != 1 {
		t.Errorf("the zero-line clause appears %d times, want 1", n)
	}
}

func TestLiquidityNotesAreChinese(t *testing.T) {
	t.Parallel()
	c := liqConfig(fullResult())
	c.Window = windowOf45(true)
	m := liqBuild(t, c)
	old := []string{
		"display only; no rule reads this",
		"Funding and credit background from stored series",
		"Practitioner construct, no evidence it leads prices.",
		"Zero is the average since late 1993; above 0 = above-average stress.",
		"above 0 means tighter than average",
	}
	texts := map[string]any{
		"lead note":        m["lead"].(map[string]any)["note"],
		"sentence":         m["sentence"],
		"net liquidity":    liqTap(m, "net_liquidity")["note"],
		"stlfsi":           liqTap(m, "stlfsi")["note"],
		"zero line (NFCI)": liqLine(m, 3)["sentence"],
	}
	for name, v := range texts {
		s, _ := v.(string)
		han := false
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				han = true
			}
		}
		if !han {
			t.Errorf("%s holds no Chinese character: %q", name, s)
		}
		for _, o := range old {
			if strings.Contains(s, o) {
				t.Errorf("%s holds the old English %q", name, o)
			}
		}
	}
	// With events the sentence drops the events clause; it is Chinese as well.
	for _, s := range []string{sentenceLiq, sentenceLiqEv} {
		if !strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			t.Errorf("sentence %q holds no Chinese character", s)
		}
	}
}

func TestLiquiditySentenceWithEventsIsChinese(t *testing.T) {
	t.Parallel()
	c := liqConfig(fullResult())
	c.Events = &fakeEvents{}
	m := liqBuild(t, c)
	got, _ := m["sentence"].(string)
	if got != sentenceLiqEv || got == sentenceLiq {
		t.Errorf("sentence with events = %q, want the events-present sentence", got)
	}
	if !strings.ContainsFunc(got, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		t.Errorf("sentence %q holds no Chinese character", got)
	}
}

// A nil SeriesReader reads no series: the block is built from empty series and shows its gaps.
func TestLiquidityNilSeriesReader(t *testing.T) {
	t.Parallel()
	var seen liquidityapi.Input
	c := cfg("DGS10")
	c.Liquidity = func(in liquidityapi.Input) liquidityapi.Result {
		seen = in
		return liquidityapi.Result{
			Reserves: liquidityapi.Num{Reason: compute.NoInput},
			SOFR:     liquidityapi.Num{Reason: compute.NoInput},
		}
	}
	var vm viewModel
	if err := withLiquidity(t.Context(), nil, c, mustDay(t, "2026-11-13"), &vm); err != nil {
		t.Fatal(err)
	}
	if vm.Liquidity == nil || vm.SchemaVersion != 2 {
		t.Fatalf("block not built: %+v", vm)
	}
	if seen.WRESBAL != nil || seen.SOFR != nil || seen.BAMLH0A0HYM2 != nil {
		t.Errorf("series read from a nil reader: %+v", seen)
	}
	b, err := json.Marshal(vm.Liquidity)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if !isGap(liqLine(map[string]any{"liquidity": m}, 0)["sentence"], "no_data") {
		t.Errorf("reserves line %v", liqLine(map[string]any{"liquidity": m}, 0))
	}
}

func mustDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(dayLayout, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSofrIorbSameDayText(t *testing.T) {
	t.Parallel()
	r := fullResult()
	r.IORB = num("3.9", "2026-11-10")
	m := liqBuild(t, liqConfig(r))
	want := "SOFR 3.92%\uff0811-12\uff09\uff0cIORB 3.90%\uff0811-10\uff09\uff1bSOFR \u6bd4 IORB \u9ad8 2.0 \u4e2a\u57fa\u70b9\uff0811-12\uff09\uff1bSOFR \u7b2c 99 \u767e\u5206\u4f4d 3.98%\uff0811-12\uff09\u3002" //nolint:lll // escaped Chinese literal
	if got := liqLine(m, 1)["sentence"]; got != want {
		t.Errorf("got %v", got)
	}
}
