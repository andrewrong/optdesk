package home_companies_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/contracts/gen"
	"github.com/andrewrong/optdesk/internal/pages/home_companies"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
	"github.com/andrewrong/optdesk/internal/store"
)

const schemaHost = "https://optdesk.invalid/schemas/"

var fixedAt = time.Date(2026, 11, 10, 13, 0, 0, 0, time.UTC)

type key struct{ name, subject string }

// fakeView returns the rows stored under (name, subject), cut to the asked days.
type fakeView struct {
	rows map[key][]contracts.ReadingRecord
	err  error
}

func (f fakeView) WinnerReadings(_ context.Context, name, _, subject string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []contracts.ReadingRecord
	for _, r := range f.rows[key{name, subject}] {
		d := r.Day.Format("2006-01-02")
		if d >= string(from) && d <= string(to) {
			out = append(out, r)
		}
	}
	return out, nil
}

func (fakeView) Close() error { return nil }

func rec(name, subject, day, value, state string) contracts.ReadingRecord {
	r := contracts.ReadingRecord{Name: name, Subject: subject, SubjectKind: "underlying", State: gen.ReadingRecordState(state)}
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		panic(err)
	}
	r.Day.Time = d
	if value != "" {
		r.Value = &value
	}
	return r
}

func validate(t *testing.T, b []byte) {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(pagestest.FileLoader{})
	s, err := c.Compile(schemaHost + "page.held_companies_summary.v3.json")
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Validate(v); err != nil {
		t.Fatalf("output is invalid: %v\n%s", err, b)
	}
}

func config(read home_companies.Config) home_companies.Config {
	read.Today = func() contracts.Day { return "2026-11-10" }
	read.RunID, read.BuildID, read.Scope = "run-1", "build-1", "home"
	return read
}

func okView() fakeView {
	return fakeView{rows: map[key][]contracts.ReadingRecord{
		{"valuation.buy_band", "DEMOA"}: {rec("valuation.buy_band", "DEMOA", "2026-11-10", "142.500000", "ok")},
		{"market.hv30_own", "DEMOA"}:    {rec("market.hv30_own", "DEMOA", "2026-11-10", "0.3125", "ok")},
		{"market.iv30_own", "DEMOA"}:    {rec("market.iv30_own", "DEMOA", "2026-11-10", "0.401", "ok")},
		{"market.ivp_own", "DEMOA"}:     {missingOwn("DEMOA", "2026-11-10", 2, 100)},
		{"market.ivp_ibkr", "DEMOA"}:    {rec("market.ivp_ibkr", "DEMOA", "2026-11-09", "0.730159", "ok")},
	}}
}

func build(t *testing.T, cfg home_companies.Config) (map[string]any, []byte) {
	t.Helper()
	b, err := home_companies.Build(t.Context(), cfg, fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m, b
}

func TestGolden(t *testing.T) {
	t.Parallel()
	_, b := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Issuer: "cik:0000000001", Market: "US", Symbol: "DEMOA", HandPrice: "85.5"}},
		Read: okView(),
	}))
	var got bytes.Buffer
	if err := json.Indent(&got, b, "", "  "); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "ok.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(got.String()) != strings.TrimSpace(string(want)) {
		t.Errorf("output differs from testdata/ok.golden.json:\n%s", got.String())
	}
}

func TestRowWithNoReadingIsGaps(t *testing.T) {
	t.Parallel()
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Issuer: "cik:0000000002", Market: "US", Symbol: "NONE", HandPrice: "42"}},
		Read: okView(),
	}))
	card := m["card"].(map[string]any)
	row := card["rows"].([]any)[0].(map[string]any)
	price := row["price"].(map[string]any)
	if price["kind"] != "gap" || price["reason"] != "no_data" || !strings.Contains(price["text"].(string), "hand 42") {
		t.Errorf("price = %v, want a no_data gap that keeps the hand price", price)
	}
	if m["run_status"] != "partial" {
		t.Errorf("run_status = %v, want partial", m["run_status"])
	}
}

func TestSharpMoveIsAGap(t *testing.T) {
	t.Parallel()
	m, _ := build(t, config(home_companies.Config{Read: okView()}))
	card := m["card"].(map[string]any)
	found := false
	for _, g := range card["gaps"].([]any) {
		if strings.Contains(g.(map[string]any)["text"].(string), "sharp") {
			found = true
		}
	}
	if !found || card["sharp_note"] == "" {
		t.Errorf("want a sharp-move gap and a note, got gaps %v note %v", card["gaps"], card["sharp_note"])
	}
}

func TestNilReadGivesNoReaderGaps(t *testing.T) {
	t.Parallel()
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Market: "US", Symbol: "DEMOA", HandPrice: "85.5"}},
	}))
	card := m["card"].(map[string]any)
	row := card["rows"].([]any)[0].(map[string]any)
	if got := row["price"].(map[string]any)["reason"]; got != "no_reader" {
		t.Errorf("price reason = %v, want no_reader", got)
	}
	if got := row["volatility"].(map[string]any)["hv30"].(map[string]any)["reason"]; got != "no_reader" {
		t.Errorf("hv30 reason = %v, want no_reader", got)
	}
}

func TestReaderErrorIsAnError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	_, err := home_companies.Build(t.Context(), config(home_companies.Config{
		Rows: []home_companies.Row{{Market: "US", Symbol: "DEMOA"}},
		Read: fakeView{err: boom},
	}), fixedAt)
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want it to wrap the reader error", err)
	}
}

func TestMissingTodayIsAnError(t *testing.T) {
	t.Parallel()
	if _, err := home_companies.Build(t.Context(), home_companies.Config{}, fixedAt); err == nil {
		t.Error("want an error when Today is not set")
	}
}

func TestOlderReadingCarriesItsDay(t *testing.T) {
	t.Parallel()
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Market: "JP", Symbol: "DEMOA"}},
		Read: okView(),
	}))
	row := m["card"].(map[string]any)["rows"].([]any)[0].(map[string]any)
	if row["currency"] != "JPY" {
		t.Errorf("currency = %v, want JPY", row["currency"])
	}
	ivp := row["volatility"].(map[string]any)["ivp"].(map[string]any)
	if ivp["text"] != "73.02% · IBKR series · 11-09" {
		t.Errorf("ivp text = %v, want 73.02%% · IBKR series · 11-09", ivp["text"])
	}
}

func missingOwn(subject, day string, code int, observations float64) contracts.ReadingRecord {
	r := rec("market.ivp_own", subject, day, "", "missing_input")
	r.ReasonCode = &code
	r.Parameters = []gen.ReadingRecordParametersElem{{Param: "observations", ValueNum: &observations}}
	return r
}

func ivpOf(t *testing.T, view fakeView) map[string]any {
	t.Helper()
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Market: "US", Symbol: "DEMOA"}},
		Read: view,
	}))
	row := m["card"].(map[string]any)["rows"].([]any)[0].(map[string]any)
	return row
}

func TestIVPSourceOrder(t *testing.T) {
	t.Parallel()
	ibkr := rec("market.ivp_ibkr", "DEMOA", "2026-11-10", "0.5", "ok")
	cases := []struct {
		name      string
		own       []contracts.ReadingRecord
		ibkr      []contracts.ReadingRecord
		wantKind  string
		wantValue float64
		wantText  string
		wantLabel string
	}{
		{"own wins over ibkr", []contracts.ReadingRecord{rec("market.ivp_own", "DEMOA", "2026-11-10", "0.7", "ok")}, []contracts.ReadingRecord{ibkr},
			"value", 70, "70.00% · own series", "ivp_v1"},
		{"ibkr when own is missing", []contracts.ReadingRecord{missingOwn("DEMOA", "2026-11-10", 2, 100)}, []contracts.ReadingRecord{ibkr},
			"value", 50, "50.00% · IBKR series", "market.ivp_ibkr"},
		{"ibkr when own is not stored", nil, []contracts.ReadingRecord{ibkr},
			"value", 50, "50.00% · IBKR series", "market.ivp_ibkr"},
		{"both missing names own reason", []contracts.ReadingRecord{missingOwn("DEMOA", "2026-11-10", 2, 100)},
			[]contracts.ReadingRecord{rec("market.ivp_ibkr", "DEMOA", "2026-11-10", "", "missing_input")},
			"gap", 0, "IV percentile: 历史不足，自有 IV30 交易日 100/252", ""},
		{"stale input", []contracts.ReadingRecord{missingOwn("DEMOA", "2026-11-10", 3, 0)}, nil,
			"gap", 0, "IV percentile: 输入过期，自有 IV30 已过时", ""},
		{"no input", []contracts.ReadingRecord{missingOwn("DEMOA", "2026-11-10", 1, 0)}, nil,
			"gap", 0, "IV percentile: 无输入，当日没有 IV30 读数", ""},
		{"bad input", []contracts.ReadingRecord{missingOwn("DEMOA", "2026-11-10", 5, 0)}, nil,
			"gap", 0, "IV percentile: 输入有误，自有 IV30 历史不可用", ""},
		{"no own row", nil, nil,
			"gap", 0, "IV percentile: 没有已存的自有 IV30 历史", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			v := okView()
			v.rows[key{"market.ivp_own", "DEMOA"}] = tc.own
			v.rows[key{"market.ivp_ibkr", "DEMOA"}] = tc.ibkr
			row := ivpOf(t, v)
			vol := row["volatility"].(map[string]any)
			ivp := vol["ivp"].(map[string]any)
			if ivp["kind"] != tc.wantKind || ivp["text"] != tc.wantText {
				t.Fatalf("ivp = %v, want kind %s text %q", ivp, tc.wantKind, tc.wantText)
			}
			if tc.wantKind == "value" {
				if ivp["value"].(float64) != tc.wantValue {
					t.Errorf("value = %v, want %v", ivp["value"], tc.wantValue)
				}
				if !strings.Contains(vol["label"].(string), tc.wantLabel) {
					t.Errorf("label = %q, want it to name %s", vol["label"], tc.wantLabel)
				}
			}
		})
	}
}

func notOkRow(name, subject, day, reason string) contracts.ReadingRecord {
	r := rec(name, subject, day, "", "missing_input")
	r.Parameters = []gen.ReadingRecordParametersElem{{Param: "reason", ValueTag: &reason}}
	return r
}

func gapTexts(t *testing.T, read fakeView) (price, hv, iv string) {
	t.Helper()
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Issuer: "cik:0000000003", Market: "US", Symbol: "DEMOB"}},
		Read: read,
	}))
	row := m["card"].(map[string]any)["rows"].([]any)[0].(map[string]any)
	vol := row["volatility"].(map[string]any)
	text := func(v any) string { return v.(map[string]any)["text"].(string) }
	return text(row["price"]), text(vol["hv30"]), text(vol["iv30"])
}

func TestBandNotOkFewerThan5YearsNamesTheNeed(t *testing.T) {
	t.Parallel()
	price, _, _ := gapTexts(t, fakeView{rows: map[key][]contracts.ReadingRecord{
		{"valuation.buy_band", "DEMOB"}: {notOkRow("valuation.buy_band", "DEMOB", "2026-11-10", "fewer_than_5_years")},
	}})
	want := "valuation band: 需要 5 年基本面数据，已存数据不足；载入 5 年后显示"
	if price != want {
		t.Errorf("price text = %q, want %q", price, want)
	}
}

func TestBandNotOkOtherReasonReadsUnderscoresAsSpaces(t *testing.T) {
	t.Parallel()
	price, _, _ := gapTexts(t, fakeView{rows: map[key][]contracts.ReadingRecord{
		{"valuation.buy_band", "DEMOB"}: {notOkRow("valuation.buy_band", "DEMOB", "2026-11-10", "no_price_input")},
	}})
	if want := "valuation band: 缺少输入（no price input）"; price != want {
		t.Errorf("price text = %q, want %q", price, want)
	}
}

func TestNoBandRowSaysNotComputedYet(t *testing.T) {
	t.Parallel()
	price, hv, iv := gapTexts(t, fakeView{})
	want := "valuation band: 尚未计算，随下一次数据运行给出"
	if price != want {
		t.Errorf("price text = %q, want %q", price, want)
	}
	if want := "HV30: 尚未计算，随下一次数据运行给出"; hv != want {
		t.Errorf("hv30 text = %q, want %q", hv, want)
	}
	if want := "IV30: 尚未计算，随下一次数据运行给出"; iv != want {
		t.Errorf("iv30 text = %q, want %q", iv, want)
	}
}

func TestHVNotOkRowWithReasonNamesIt(t *testing.T) {
	t.Parallel()
	_, hv, _ := gapTexts(t, fakeView{rows: map[key][]contracts.ReadingRecord{
		{"market.hv30_own", "DEMOB"}: {notOkRow("market.hv30_own", "DEMOB", "2026-11-10", "short_history")},
	}})
	if want := "HV30: 缺少输入（short history）"; hv != want {
		t.Errorf("hv30 text = %q, want %q", hv, want)
	}
}

type fakeBars struct {
	bars  []contracts.PriceBar
	err   error
	calls atomic.Int32
}

func (f *fakeBars) PriceBars(context.Context, int64, string, contracts.Day, contracts.Day) ([]contracts.PriceBar, error) {
	f.calls.Add(1)
	return f.bars, f.err
}

type fakeFigures struct {
	blockapi.PageFigures
	d1, d5 compute.FigureValue
}

func (f fakeFigures) Moves(in []blockapi.CloseIn) []blockapi.MoveLine {
	return []blockapi.MoveLine{{Name: in[0].Name, D1: f.d1, D5: f.d5}}
}

func sixBars() []contracts.PriceBar {
	var out []contracts.PriceBar
	for i := range 6 {
		d := time.Date(2026, 11, 5+i, 0, 0, 0, 0, time.UTC)
		out = append(out, contracts.PriceBar{Close: strconv.Itoa(100 + i), SessionDay: types.SerializableDate{Time: d}})
	}
	return out
}

func changeRow(t *testing.T, bars *fakeBars, figs blockapi.NewPageFiguresFunc, id int64) map[string]any {
	t.Helper()
	cfg := home_companies.Config{
		Rows:    []home_companies.Row{{Issuer: "cik:0000000003", Market: "US", Symbol: "DEMOB", InstrumentID: id}},
		Figures: figs,
	}
	if bars != nil {
		cfg.Bars = bars
	}
	m, _ := build(t, config(cfg))
	return m["card"].(map[string]any)["rows"].([]any)[0].(map[string]any)
}

func fakeFiguresFunc(d1, d5 compute.FigureValue) blockapi.NewPageFiguresFunc {
	return func() blockapi.PageFigures { return fakeFigures{d1: d1, d5: d5} }
}

func TestChangeFigures(t *testing.T) {
	t.Parallel()
	row := changeRow(t, &fakeBars{bars: sixBars()}, fakeFiguresFunc(
		compute.FigureValue{Value: "0.99"}, compute.FigureValue{Value: "-5.00"}), 7)
	d1 := row["day_change"].(map[string]any)
	if d1["kind"] != "value" || d1["value"] != 0.99 || d1["text"] != "+0.99%" ||
		d1["unit"] != "percent" || d1["tone"] != "none" {
		t.Errorf("day_change = %v", d1)
	}
	d5 := row["five_day_change"].(map[string]any)
	if d5["text"] != "−5.00%" || d5["unit"] != "percent" {
		t.Errorf("five_day_change = %v", d5)
	}
}

func TestChangeNegativeUsesTypographicMinus(t *testing.T) {
	t.Parallel()
	row := changeRow(t, &fakeBars{bars: sixBars()}, fakeFiguresFunc(
		compute.FigureValue{Value: "-1.44"}, compute.FigureValue{Value: "-5.32"}), 7)
	for _, c := range []struct {
		key, text string
		value     float64
	}{{"day_change", "\u22121.44%", -1.44}, {"five_day_change", "\u22125.32%", -5.32}} {
		f := row[c.key].(map[string]any)
		if f["text"] != c.text || f["value"] != c.value || f["unit"] != "percent" || f["tone"] != "none" {
			t.Errorf("%s = %v", c.key, f)
		}
	}
	zero := changeRow(t, &fakeBars{bars: sixBars()}, fakeFiguresFunc(
		compute.FigureValue{Value: "0.00"}, compute.FigureValue{Value: "0.00"}), 7)
	if z := zero["day_change"].(map[string]any); z["text"] != "0.00%" {
		t.Errorf("zero day_change = %v", z)
	}
}

func TestChangeGapFromFigure(t *testing.T) {
	t.Parallel()
	row := changeRow(t, &fakeBars{bars: sixBars()}, fakeFiguresFunc(
		compute.FigureValue{Value: "1.00"}, compute.FigureValue{Gap: "no_data"}), 7)
	if row["day_change"].(map[string]any)["kind"] != "value" {
		t.Errorf("day_change = %v, want a figure", row["day_change"])
	}
	g := row["five_day_change"].(map[string]any)
	text, _ := g["text"].(string)
	if g["kind"] != "gap" || g["reason"] != "no_data" || !strings.Contains(text, "5-day change") || !strings.Contains(text, "no data") {
		t.Errorf("five_day_change = %v", g)
	}
}

func TestChangeNoReader(t *testing.T) {
	t.Parallel()
	row := changeRow(t, nil, fakeFiguresFunc(compute.FigureValue{}, compute.FigureValue{}), 7)
	for k, want := range map[string]string{
		"day_change":      "day change: 未设置读取器",
		"five_day_change": "5-day change: 未设置读取器",
	} {
		g := row[k].(map[string]any)
		if g["reason"] != "no_reader" || g["text"] != want {
			t.Errorf("%s = %v, want no_reader %q", k, g, want)
		}
	}
	row = changeRow(t, &fakeBars{}, nil, 7)
	if row["day_change"].(map[string]any)["reason"] != "no_reader" {
		t.Errorf("nil Figures: day_change = %v", row["day_change"])
	}
}

func TestChangeNoInstrument(t *testing.T) {
	t.Parallel()
	bars := &fakeBars{bars: sixBars()}
	row := changeRow(t, bars, fakeFiguresFunc(compute.FigureValue{}, compute.FigureValue{}), 0)
	for k, want := range map[string]string{
		"day_change":      "day change: no instrument",
		"five_day_change": "5-day change: no instrument",
	} {
		g := row[k].(map[string]any)
		if g["reason"] != "no_data" || g["text"] != want {
			t.Errorf("%s = %v, want no_data %q", k, g, want)
		}
	}
	if n := bars.calls.Load(); n != 0 {
		t.Errorf("PriceBars called %d times, want 0", n)
	}
}

func TestChangeReaderError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	_, err := home_companies.Build(t.Context(), config(home_companies.Config{
		Rows:    []home_companies.Row{{Market: "US", Symbol: "DEMOB", InstrumentID: 7}},
		Bars:    &fakeBars{err: boom},
		Figures: fakeFiguresFunc(compute.FigureValue{}, compute.FigureValue{}),
	}), fixedAt)
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "DEMOB") {
		t.Errorf("err = %v, want boom naming DEMOB", err)
	}
}

type fakeEarnings struct {
	rows []contracts.EarningsDate
	err  error
}

func (f fakeEarnings) EarningsDates(context.Context, string, contracts.Day, contracts.Day) ([]contracts.EarningsDate, error) {
	return f.rows, f.err
}

func earnRow(status, report string) contracts.EarningsDate {
	r := contracts.EarningsDate{Status: gen.EarningsDateStatus(status)}
	if report != "" {
		d, err := time.Parse("2006-01-02", report)
		if err != nil {
			panic(err)
		}
		r.ReportDate = &types.SerializableDate{Time: d}
	}
	return r
}

func earningsOf(t *testing.T, er store.EarningsDateReader) map[string]any {
	t.Helper()
	m, _ := build(t, config(home_companies.Config{
		Rows:     []home_companies.Row{{Issuer: "cik:0000000003", Market: "US", Symbol: "DEMOB"}},
		Read:     fakeView{},
		Earnings: er,
	}))
	return m["card"].(map[string]any)["rows"].([]any)[0].(map[string]any)["earnings"].(map[string]any)
}

func TestEarningsCell(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		er   store.EarningsDateReader
		want map[string]any
	}{
		{"future", fakeEarnings{rows: []contracts.EarningsDate{earnRow("listed", "2026-11-28"), earnRow("listed", "2026-11-12")}},
			map[string]any{"kind": "value", "date": "2026-11-12", "text": "11-12"}},
		{"future two", fakeEarnings{rows: []contracts.EarningsDate{earnRow("listed", "2026-11-10"), earnRow("listed", "2026-11-28")}},
			map[string]any{"kind": "value", "date": "2026-11-10", "text": "11-10"}},
		{"today", fakeEarnings{rows: []contracts.EarningsDate{earnRow("listed", "2026-11-10")}},
			map[string]any{"kind": "value", "date": "2026-11-10", "text": "11-10"}},
		{"past", fakeEarnings{rows: []contracts.EarningsDate{earnRow("listed", "2026-11-03")}},
			map[string]any{"kind": "value", "date": "2026-11-03", "text": "已公布 11-03"}},
		{"no row", fakeEarnings{},
			map[string]any{"kind": "gap", "reason": "no_data", "text": "earnings date: 暂无列出的日期"}},
		{"not listed", fakeEarnings{rows: []contracts.EarningsDate{earnRow("none", "")}},
			map[string]any{"kind": "gap", "reason": "no_data", "text": "earnings date: 暂无列出的日期"}},
		{"listed without date", fakeEarnings{rows: []contracts.EarningsDate{earnRow("listed", "")}},
			map[string]any{"kind": "gap", "reason": "no_data", "text": "earnings date: 暂无列出的日期"}},
		{"nil reader", nil,
			map[string]any{"kind": "gap", "reason": "no_reader", "text": "earnings date: 未设置读取器"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := earningsOf(t, tc.er)
			if len(got) != len(tc.want) {
				t.Errorf("cell = %v, want %v", got, tc.want)
			}
			for k, w := range tc.want {
				if got[k] != w {
					t.Errorf("cell = %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestEarningsCellFutureRowSurvivesAbsent(t *testing.T) {
	t.Parallel()
	got := earningsOf(t, fakeEarnings{rows: []contracts.EarningsDate{earnRow("listed", "2026-11-20"), earnRow("absent", "")}})
	if got["kind"] != "value" || got["date"] != "2026-11-20" || got["text"] != "11-20" {
		t.Errorf("cell = %v, want the value of 2026-11-20", got)
	}
}

func TestEarningsReaderErrorFailsBuild(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	_, err := home_companies.Build(t.Context(), config(home_companies.Config{
		Rows:     []home_companies.Row{{Issuer: "cik:0000000003", Market: "US", Symbol: "DEMOB"}},
		Read:     fakeView{},
		Earnings: fakeEarnings{err: boom},
	}), fixedAt)
	if !errors.Is(err, boom) {
		t.Errorf("Build error = %v, want %v", err, boom)
	}
}

type countingEarnings struct{ calls *atomic.Int32 }

func (c countingEarnings) EarningsDates(context.Context, string, contracts.Day, contracts.Day) ([]contracts.EarningsDate, error) {
	c.calls.Add(1)
	return nil, nil
}

func TestEarningsCellNoIssuerReadsNothing(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	b, err := home_companies.Build(t.Context(), config(home_companies.Config{
		Rows:     []home_companies.Row{{Issuer: "", Market: "US", Symbol: "SGOV"}},
		Read:     fakeView{},
		Earnings: countingEarnings{calls: &calls},
	}), fixedAt)
	if err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	got := m["card"].(map[string]any)["rows"].([]any)[0].(map[string]any)["earnings"].(map[string]any)
	if got["kind"] != "gap" || got["reason"] != "no_data" || got["text"] != "earnings date: 无发行人" {
		t.Errorf("cell = %v, want the no-issuer gap", got)
	}
	if n := calls.Load(); n != 0 {
		t.Errorf("EarningsDates called %d times, want 0", n)
	}
}

func TestCompaniesCardGapsAreChinese(t *testing.T) {
	t.Parallel()
	rows := []home_companies.Row{{Issuer: "cik:0000000003", Market: "US", Symbol: "DEMOB"}}
	bad := okView()
	for _, n := range []string{"valuation.buy_band", "market.hv30_own", "market.iv30_own"} {
		bad.rows[key{n, "DEMOB"}] = []contracts.ReadingRecord{rec(n, "DEMOB", "2026-11-10", "abc", "ok")}
	}
	cases := []struct {
		name string
		cfg  home_companies.Config
	}{
		{"no reader", home_companies.Config{Rows: rows}},
		{"reading absent", home_companies.Config{Rows: rows, Read: fakeView{}}},
		{"reading not a number", home_companies.Config{Rows: rows, Read: bad}},
		{"missing band", home_companies.Config{Rows: rows, Read: fakeView{rows: map[key][]contracts.ReadingRecord{
			{"valuation.buy_band", "DEMOB"}: {notOkRow("valuation.buy_band", "DEMOB", "2026-11-10", "fewer_than_5_years")},
		}}}},
	}
	old := []string{"reader not set", "not computed yet", "missing input", "no stored reading", "is not a number",
		"has no currency", "no sharpmove", "needs 5 years", "no issuer", "none listed", "short history,",
		"stale input,", "bad input,", "no own IV30", "with a price line"}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, _ := build(t, config(tc.cfg))
			card := m["card"].(map[string]any)
			texts := []string{card["say"].(string)}
			for _, g := range card["gaps"].([]any) {
				texts = append(texts, g.(map[string]any)["text"].(string))
			}
			row := card["rows"].([]any)[0].(map[string]any)
			vol := row["volatility"].(map[string]any)
			for _, c := range []any{row["price"], row["earnings"], row["day_change"], vol["hv30"], vol["iv30"], vol["ivp"]} {
				if g, ok := c.(map[string]any); ok && g["kind"] == "gap" {
					texts = append(texts, g["text"].(string))
				}
			}
			gaps := 0
			for _, text := range texts {
				for _, o := range old {
					if strings.Contains(text, o) {
						t.Errorf("text %q holds the old sentence %q", text, o)
					}
				}
				if !strings.ContainsFunc(text, func(r rune) bool { return r >= 0x4e00 && r <= 0x9fff }) {
					t.Errorf("text %q holds no Chinese character", text)
				}
				gaps++
			}
			if gaps < 3 {
				t.Errorf("checked %d texts, want gaps of the card and the row", gaps)
			}
		})
	}
}

func TestCardDateIsHonest(t *testing.T) {
	t.Parallel()
	view := fakeView{rows: map[key][]contracts.ReadingRecord{
		{"valuation.buy_band", "DEMOA"}: {rec("valuation.buy_band", "DEMOA", "2026-11-04", "142.5", "ok")},
		{"market.hv30_own", "DEMOA"}:    {rec("market.hv30_own", "DEMOA", "2026-11-10", "0.31", "ok")},
	}}
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Issuer: "cik:0000000001", Market: "US", Symbol: "DEMOA"}},
		Read: view,
	}))
	c := m["card"].(map[string]any)
	if got := c["stale"].(map[string]any)["text"]; got != "Data of 11-04 to 11-10" {
		t.Errorf("stale text = %v, want the range of the inputs", got)
	}
	if got := c["stale"].(map[string]any)["data_time"]; got != "2026-11-04T00:00:00+08:00" {
		t.Errorf("data_time = %v, want the oldest input day", got)
	}
	if got := c["data_times_text"]; got != "Data day 11-04 to 11-10" {
		t.Errorf("data_times_text = %v", got)
	}
}

func TestCardDateCountsDailyBarsAndMarksChange(t *testing.T) {
	t.Parallel()
	old := []contracts.PriceBar{}
	for i := range 6 {
		d := time.Date(2026, 11, 2+i, 0, 0, 0, 0, time.UTC)
		old = append(old, contracts.PriceBar{Close: strconv.Itoa(100 + i), SessionDay: types.SerializableDate{Time: d}})
	}
	cfg := config(home_companies.Config{
		Rows:    []home_companies.Row{{Issuer: "cik:0000000001", Market: "JP", Symbol: "DEMOJ", InstrumentID: 9}},
		Read:    fakeView{rows: map[key][]contracts.ReadingRecord{{"market.hv30_own", "DEMOJ"}: {rec("market.hv30_own", "DEMOJ", "2026-11-10", "0.3", "ok")}}},
		Bars:    &fakeBars{bars: old},
		Figures: fakeFiguresFunc(compute.FigureValue{Value: "1.50"}, compute.FigureValue{Value: "2.00"}),
	})
	m, _ := build(t, cfg)
	c := m["card"].(map[string]any)
	if got := c["stale"].(map[string]any)["text"]; got != "Data of 11-07 to 11-10" {
		t.Errorf("stale text = %v, want the bar day as the oldest input", got)
	}
	row := c["rows"].([]any)[0].(map[string]any)
	if got := row["day_change"].(map[string]any)["text"]; got != "+1.50% · 11-07" {
		t.Errorf("day_change text = %v, want the bar day marked", got)
	}
	if got := row["five_day_change"].(map[string]any)["text"]; got != "+2.00% · 11-07" {
		t.Errorf("five_day_change text = %v", got)
	}
}

func TestNotConfiguredText(t *testing.T) {
	t.Parallel()
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{
			{Market: "US", Symbol: "SGOV", BandOff: true, VolatilityOff: true},
			{Market: "US", Symbol: "DEMOB"},
		},
		Read: fakeView{},
	}))
	rows := m["card"].(map[string]any)["rows"].([]any)
	text := func(v any) string { return v.(map[string]any)["text"].(string) }
	off := rows[0].(map[string]any)
	vol := off["volatility"].(map[string]any)
	for name, got := range map[string]string{
		"band": text(off["price"]), "hv30": text(vol["hv30"]), "iv30": text(vol["iv30"]), "ivp": text(vol["ivp"]),
	} {
		if !strings.HasSuffix(got, "未配置计算") || strings.Contains(got, "随下一次") {
			t.Errorf("%s text = %q, want 未配置计算", name, got)
		}
	}
	on := rows[1].(map[string]any)
	if got := text(on["price"]); !strings.Contains(got, "尚未计算") {
		t.Errorf("a configured row keeps the pending text, got %q", got)
	}
}

// covers: A4
func TestCompaniesMissingIvMarksOnlyRow(t *testing.T) {
	t.Parallel()
	view := fakeView{rows: map[key][]contracts.ReadingRecord{
		{"market.hv30_own", "DEMOJ"}: {rec("market.hv30_own", "DEMOJ", "2026-11-10", "0.31", "ok")},
		{"market.iv30_own", "DEMOJ"}: {
			rec("market.iv30_own", "DEMOJ", "2026-11-03", "0.401", "ok"),
			notOkRow("market.iv30_own", "DEMOJ", "2026-11-10", "short_history"),
		},
	}}
	m, _ := build(t, config(home_companies.Config{
		Rows: []home_companies.Row{{Market: "JP", Symbol: "DEMOJ"}},
		Read: view,
	}))
	c := m["card"].(map[string]any)
	if c["stale"].(map[string]any)["is_stale"] != false {
		t.Errorf("one row's missing IV30 made the card stale: %v", c["stale"])
	}
	row := c["rows"].([]any)[0].(map[string]any)
	iv := row["volatility"].(map[string]any)["iv30"].(map[string]any)["text"].(string)
	for _, want := range []string{"11-03", "short history"} {
		if !strings.Contains(iv, want) {
			t.Errorf("iv30 text %q lacks %q", iv, want)
		}
	}
}
