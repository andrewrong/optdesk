package home_options_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/home_options"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
	"github.com/andrewrong/optdesk/internal/store"
)

const day = "2026-11-05"

var zone = time.FixedZone("CST", 8*3600)
var generated = time.Date(2026, 11, 6, 9, 30, 0, 0, zone)

// ledger is a fake reader: one alias per key, a row per transaction (the attributes are not read by the fake replay).
type ledger struct {
	aliases  map[string]int
	err      error
	recorded time.Time // RecordedAt of every row; zero when unset
}

func (l ledger) FlexTradeRows(_ context.Context, alias string) ([]store.FlexTradeRow, error) {
	if l.err != nil {
		return nil, l.err
	}
	rows := []store.FlexTradeRow{}
	for i := range l.aliases[alias] {
		rows = append(rows, store.FlexTradeRow{Alias: alias, TransactionID: string(rune('a' + i)), Revision: 1, Attributes: "{}", RecordedAt: l.recorded})
	}
	return rows, nil
}

func (ledger) LatestOkFetch(context.Context, string, string) (store.FlexFetchRecord, bool, error) {
	return store.FlexFetchRecord{}, false, nil
}

func (l ledger) StoredAliases(context.Context) ([]string, error) {
	if l.err != nil {
		return nil, l.err
	}
	out := []string{}
	for a := range l.aliases {
		out = append(out, a)
	}
	return out, nil
}

// replayer returns fixed positions whatever the trades are.
type replayer struct{ positions []compute.LedgerPosition }

func (r replayer) Replay(compute.LedgerInput, compute.LedgerParams) compute.LedgerResult {
	return compute.LedgerResult{RuleVersion: 1, Positions: r.positions}
}

func pos() compute.LedgerPosition {
	return compute.LedgerPosition{Currency: "USD", Status: "closed", OpenedOn: "2026-10-20", ClosedOn: "2026-11-04"}
}

// results is a fake OptionResults: it returns sections whatever the input is and records the input.
type results struct {
	sections []compute.ResultSection
	seen     *compute.ResultInput
}

func (r results) Summarise(in compute.ResultInput) compute.ResultSummary {
	if r.seen != nil {
		*r.seen = in
	}
	return compute.ResultSummary{Sections: r.sections}
}

func sold(premium, realized, kept string, months ...compute.ResultMonth) compute.ResultSection {
	return compute.ResultSection{Side: "sold", Currency: "USD", Months: months, Premium: premium, Realized: realized, KeptShare: kept}
}

func cfg(l store.OptionLedgerReader, r compute.OptionResults, ps ...compute.LedgerPosition) home_options.Config {
	return home_options.Config{
		RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone, Ledger: l,
		Replay:  func() compute.OptionLedger { return replayer{ps} },
		Results: func() compute.OptionResults { return r },
	}
}

func okCfg(secs ...compute.ResultSection) home_options.Config {
	return cfg(ledger{aliases: map[string]int{"main": 2}}, results{sections: secs}, pos())
}

func build(t *testing.T, c home_options.Config) []byte {
	t.Helper()
	b, err := home_options.Build(context.Background(), c, day, generated)
	if err != nil {
		t.Fatal(err)
	}
	sc := jsonschema.NewCompiler()
	sc.AssertFormat()
	sc.UseLoader(pagestest.FileLoader{})
	s, err := sc.Compile("https://optdesk.invalid/schemas/page.options_summary.v4.json")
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
	return b
}

func card(t *testing.T, c home_options.Config) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(build(t, c), &m); err != nil {
		t.Fatal(err)
	}
	return m["card"].(map[string]any)
}

func tileFigure(c map[string]any, k string) map[string]any {
	return c["tiles"].(map[string]any)[k].(map[string]any)["figure"].(map[string]any)
}

func TestGoldenOK(t *testing.T) {
	t.Parallel()
	got := build(t, okCfg(sold("1234.5000", "-15.2500", "-0.012355",
		compute.ResultMonth{Month: "2026-09", Premium: "200.0000"},
		compute.ResultMonth{Month: "2026-11", Premium: "300.0000"})))
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, got, "", "  "); err != nil {
		t.Fatal(err)
	}
	pretty.WriteByte('\n')
	want, err := os.ReadFile(filepath.Join("testdata", "ok.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pretty.Bytes(), want) {
		t.Fatalf("golden differs:\n%s", pretty.Bytes())
	}
}

// The premium tile is the Premium of the sold USD section, copied; the caption carries Realized
// and KeptShare.
func TestTilesEqualTheSectionFields(t *testing.T) {
	t.Parallel()
	c := card(t, okCfg(sold("1234.5000", "-15.2500", "-0.012355")))
	f := tileFigure(c, "premium_month_usd")
	if f["text"] != "+$1,234.50" || f["value"].(float64) != 1234.5 || f["tone"] != "up" || f["unit"] != "usd_signed" {
		t.Fatalf("figure = %v", f)
	}
	caption := c["tiles"].(map[string]any)["premium_month_usd"].(map[string]any)["caption"].(string)
	if !strings.Contains(caption, "−$15.25") || !strings.Contains(caption, "留存比例 −1.2%") {
		t.Fatalf("caption = %q", caption)
	}
	if !strings.Contains(c["say"].(string), "+$1,234.50") {
		t.Fatalf("say = %q", c["say"])
	}
}

func TestNegativePremiumKeepsItsSign(t *testing.T) {
	t.Parallel()
	f := tileFigure(card(t, okCfg(sold("-80.0000", "", ""))), "premium_month_usd")
	if f["text"] != "−$80.00" || f["tone"] != "down" || f["value"].(float64) != -80 {
		t.Fatalf("figure = %v", f)
	}
}

// The premium of a point is the Premium of the month of the sold section with that Month; a month
// the section does not list is a gap, and the closed series stays a gap.
func TestSeriesPremiumByCloseMonth(t *testing.T) {
	t.Parallel()
	c := card(t, okCfg(sold("500.0000", "-15.2500", "",
		compute.ResultMonth{Month: "2026-09", Premium: "200.0000"},
		compute.ResultMonth{Month: "2026-11", Premium: "300.0000"})))
	pts := c["premium_series_6m"].([]any)
	want := []string{"2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"}
	text := map[int]string{3: "+$200.00", 5: "+$300.00"}
	for i, p := range pts {
		m := p.(map[string]any)
		if m["month"] != want[i] {
			t.Fatalf("month %d = %v", i, m["month"])
		}
		pr := m["premium"].(map[string]any)
		if tx, ok := text[i]; ok {
			if pr["kind"] != "value" || pr["text"] != tx {
				t.Fatalf("premium of %v = %v", m["month"], pr)
			}
		} else if pr["kind"] != "gap" || pr["reason"] != "no_data" || pr["text"] != "本月没有平仓的卖出记录" {
			t.Fatalf("premium of %v = %v", m["month"], pr)
		}
		if cl := m["closed"].(map[string]any); cl["kind"] != "gap" || cl["reason"] != "no_data" {
			t.Fatalf("closed of %v = %v", m["month"], cl)
		}
	}
	if strings.Contains(string(mustJSON(t, c["gaps"])), "按平仓月份的已结算权利金：暂无数据") {
		t.Fatalf("gaps = %v", c["gaps"])
	}
}

// With no month figure every point is a gap and the series gap stays in the card gaps.
func TestSeriesWithoutFigureKeepsGap(t *testing.T) {
	t.Parallel()
	c := card(t, okCfg(sold("1234.5000", "-15.2500", "")))
	for _, p := range c["premium_series_6m"].([]any) {
		if g := p.(map[string]any)["premium"].(map[string]any); g["kind"] != "gap" {
			t.Fatalf("premium = %v", g)
		}
	}
	if !strings.Contains(string(mustJSON(t, c["gaps"])), "按平仓月份的已结算权利金：暂无数据") {
		t.Fatalf("gaps = %v", c["gaps"])
	}
}

// The caption states the counting rule, the notes the closed P/L explanation; the series names stay short.
func TestSeriesCardTextStatesRule(t *testing.T) {
	t.Parallel()
	c := card(t, okCfg(sold("1.0000", "", "")))
	if c["premium_series_text"] != "Settled premium" || c["closed_series_text"] != "Closed P/L" {
		t.Fatalf("names = %v, %v", c["premium_series_text"], c["closed_series_text"])
	}
	s := c["premium_series_caption"].(string)
	for _, w := range []string{
		"按平仓月份", "到期、行权、被指派和买回平仓", "不扣手续费",
		"取平仓日的年月", "不做时区换算", "所有账户合并单列",
	} {
		if !strings.Contains(s, w) {
			t.Fatalf("caption lacks %q: %s", w, s)
		}
	}
	if !strings.Contains(string(mustJSON(t, c["notes"])), "不给出按月的平仓盈亏") {
		t.Fatalf("notes = %v", c["notes"])
	}
}

func TestResultsGetThePositionsOfEveryAliasAndTheDay(t *testing.T) {
	t.Parallel()
	var in compute.ResultInput
	c := cfg(ledger{aliases: map[string]int{"a": 1, "b": 1}}, results{sections: []compute.ResultSection{sold("1.0000", "", "")}, seen: &in}, pos())
	build(t, c)
	if in.AsOf != day || len(in.Positions) != 2 {
		t.Fatalf("input = %+v", in)
	}
}

func TestOtherCurrencyIsNamed(t *testing.T) {
	t.Parallel()
	hkd := sold("5.0000", "", "")
	hkd.Currency = "HKD"
	c := card(t, okCfg(sold("1.0000", "", ""), hkd))
	if !strings.Contains(string(mustJSON(t, c["gaps"])), "unsupported_currency") {
		t.Fatalf("gaps = %v", c["gaps"])
	}
}

func TestPremiumWithSubCentPlacesIsGapNotRounded(t *testing.T) {
	t.Parallel()
	g := tileFigure(card(t, okCfg(sold("1.2345", "", ""))), "premium_month_usd")
	if g["kind"] != "gap" || g["reason"] != "no_data" {
		t.Fatalf("figure = %v", g)
	}
}

func TestNoSoldSectionIsNoDataGap(t *testing.T) {
	t.Parallel()
	g := tileFigure(card(t, okCfg()), "premium_month_usd")
	if g["kind"] != "gap" || g["reason"] != "no_data" {
		t.Fatalf("figure = %v", g)
	}
}

func TestNotBuiltTilesAreGaps(t *testing.T) {
	t.Parallel()
	c := card(t, okCfg(sold("1.0000", "", "")))
	for _, k := range []string{"sold_count_month", "open_premium_usd", "max_loss_usd"} {
		if g := tileFigure(c, k); g["kind"] != "gap" || g["reason"] != "no_data" {
			t.Fatalf("%s = %v", k, g)
		}
	}
}

func allGaps(t *testing.T, c map[string]any, text string) {
	t.Helper()
	for _, k := range []string{"sold_count_month", "premium_month_usd", "open_premium_usd", "max_loss_usd"} {
		if g := tileFigure(c, k); g["kind"] != "gap" || g["reason"] != "no_data" {
			t.Fatalf("%s = %v", k, g)
		}
	}
	if !strings.Contains(string(mustJSON(t, c["gaps"])), text) {
		t.Fatalf("gaps = %v", c["gaps"])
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

func TestNilReaderIsNoDataEverywhere(t *testing.T) {
	t.Parallel()
	c := cfg(nil, results{})
	c.Ledger = nil
	allGaps(t, card(t, c), "期权账本：尚未接入")
}

func TestEmptyLedgerIsNoDataEverywhere(t *testing.T) {
	t.Parallel()
	c := card(t, cfg(ledger{aliases: map[string]int{}}, results{}))
	allGaps(t, c, "账本：暂无记录")
	if c["say"] != "期权账本：暂无记录。" {
		t.Fatalf("say = %v", c["say"])
	}
}

func TestLedgerErrorIsError(t *testing.T) {
	t.Parallel()
	c := cfg(ledger{err: errors.New("down")}, results{})
	if _, err := home_options.Build(context.Background(), c, day, generated); err == nil {
		t.Fatal("want an error")
	}
}

func TestBadConfigIsError(t *testing.T) {
	t.Parallel()
	good := okCfg(sold("1.0000", "", ""))
	noZone, noResults, noReplay, badID := good, good, good, good
	noZone.Zone = nil
	noResults.Results = nil
	noReplay.Replay = nil
	badID.RunID = "bad id"
	for name, c := range map[string]home_options.Config{"zone": noZone, "results": noResults, "replay": noReplay, "id": badID} {
		if _, err := home_options.Build(context.Background(), c, day, generated); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if _, err := home_options.Build(context.Background(), good, "2026-13-45", generated); err == nil {
		t.Error("bad day: want an error")
	}
}

func TestSeriesNamesAreShortAndCaptionHoldsExplanation(t *testing.T) {
	t.Parallel()
	cards := map[string]map[string]any{
		"ok":      card(t, okCfg(sold("1.0000", "", ""))),
		"no sold": card(t, okCfg()),
	}
	for name, c := range cards {
		if c["premium_series_text"] != "Settled premium" || c["closed_series_text"] != "Closed P/L" {
			t.Errorf("%s: names = %v, %v", name, c["premium_series_text"], c["closed_series_text"])
		}
		for _, k := range []string{"premium_series_text", "closed_series_text"} {
			if strings.ContainsAny(c[k].(string), ";:") {
				t.Errorf("%s: %s holds a sentence: %s", name, k, c[k])
			}
		}
		caption := c["premium_series_caption"].(string)
		for _, w := range []string{
			"按平仓月份", "到期、行权、被指派和买回平仓", "不扣手续费",
			"取平仓日的年月", "不做时区换算", "所有账户合并单列",
		} {
			if !strings.Contains(caption, w) {
				t.Errorf("%s: caption lacks %q: %s", name, w, caption)
			}
		}
		notes := c["notes"].([]any)
		if len(notes) != 3 || notes[2] != "平仓盈亏暂无数据：本页不给出按月的平仓盈亏。" {
			t.Errorf("%s: notes = %v", name, notes)
		}
	}
}

func cardAt(t *testing.T, l ledger, d string, at time.Time) map[string]any {
	t.Helper()
	p := compute.LedgerPosition{Currency: "USD", Status: "closed", OpenedOn: "2026-11-02", ClosedOn: "2026-11-12"}
	b, err := home_options.Build(context.Background(), cfg(l, results{sections: []compute.ResultSection{sold("1.0000", "", "")}}, p), contracts.Day(d), at)
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Card       map[string]any   `json:"card"`
		DataTimes  []map[string]any `json:"data_times"`
		StaleAfter string           `json:"stale_after"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	m.Card["data_times"] = m.DataTimes
	return m.Card
}

func TestCardIsDatedByNewestRecord(t *testing.T) {
	t.Parallel()
	rec := time.Date(2026, 11, 17, 6, 0, 0, 0, zone)
	c := cardAt(t, ledger{aliases: map[string]int{"main": 1}, recorded: rec}, "2026-11-17", time.Date(2026, 11, 17, 9, 30, 0, 0, zone))
	st := c["stale"].(map[string]any)
	if st["text"] != "Ledger as of 11-17" || st["is_stale"] != false {
		t.Fatalf("stale = %v", st)
	}
	dt := c["data_times"].([]map[string]any)
	if len(dt) != 1 || dt[0]["data_time"] != "2026-11-17T00:00:00+08:00" {
		t.Fatalf("data_times = %v", dt)
	}
}

func TestCardFallsBackToTradeDay(t *testing.T) {
	t.Parallel()
	c := cardAt(t, ledger{aliases: map[string]int{"main": 1}}, "2026-11-17", time.Date(2026, 11, 17, 9, 30, 0, 0, zone))
	st := c["stale"].(map[string]any)
	if st["text"] != "Ledger as of 11-12" {
		t.Fatalf("stale = %v", st)
	}
}

func TestKeptSharePercent(t *testing.T) {
	t.Parallel()
	c := card(t, okCfg(sold("1234.5000", "", "0.324170")))
	caption := c["tiles"].(map[string]any)["premium_month_usd"].(map[string]any)["caption"].(string)
	if !strings.HasSuffix(caption, "留存比例 32.4%") {
		t.Fatalf("caption = %q", caption)
	}
}

func TestClosedPremiumCaptionNamesTheAccounts(t *testing.T) {
	t.Parallel()
	p := compute.LedgerPosition{Currency: "USD", Status: "closed", OpenedOn: "2026-11-02", ClosedOn: "2026-11-04"}
	capOf := func(aliases map[string]int) string {
		c := card(t, cfg(ledger{aliases: aliases}, results{sections: []compute.ResultSection{sold("1234.5000", "-15.2500", "0.324170")}}, p))
		return c["tiles"].(map[string]any)["premium_month_usd"].(map[string]any)["caption"].(string)
	}
	want := "Ledger as of 11-04, 账户 a、b 合并; 所有已平仓的卖出持仓; 已实现 −$15.25; 留存比例 32.4%; 结果页只显示一个账户"
	if got := capOf(map[string]int{"a": 1, "b": 1}); got != want {
		t.Fatalf("caption = %q", got)
	}
	got := capOf(map[string]int{"a": 1})
	if got != "Ledger as of 11-04, 账户 a; 所有已平仓的卖出持仓; 已实现 −$15.25; 留存比例 32.4%" || strings.Contains(got, "结果页") {
		t.Fatalf("one alias: caption = %q", got)
	}
}

// Every note, the caption and each gap reason of the options card is Chinese, never the old English.
func TestHomeCardNotesAreChinese(t *testing.T) {
	t.Parallel()
	hkd := sold("5.0000", "", "")
	hkd.Currency = "HKD"
	c := card(t, okCfg(hkd))
	texts := []string{c["premium_series_caption"].(string)}
	for _, n := range c["notes"].([]any) {
		texts = append(texts, n.(string))
	}
	reasons := map[string]bool{}
	for _, g := range c["gaps"].([]any) {
		m := g.(map[string]any)
		reasons[m["reason"].(string)] = true
		if m["reason"] == "unsupported_currency" {
			texts = append(texts, m["text"].(string))
		}
	}
	maxLoss := c["tiles"].(map[string]any)["max_loss_usd"].(map[string]any)["figure"].(map[string]any)
	texts = append(texts, maxLoss["text"].(string))
	if len(c["notes"].([]any)) != 3 || !reasons["unsupported_currency"] {
		t.Fatalf("card lacks the notes or the currency gap: %v", c)
	}
	old := []string{"Premium counts", "Premium and realised", "Closed P/L has no data", "USD, by closing month",
		"Max loss needs", "non-USD positions"}
	for _, s := range texts {
		if !regexp.MustCompile(`\p{Han}`).MatchString(s) {
			t.Errorf("no Chinese character: %q", s)
		}
		for _, o := range old {
			if strings.Contains(s, o) {
				t.Errorf("old English %q in %q", o, s)
			}
		}
	}
}

func TestCardTextsAreChinese(t *testing.T) {
	t.Parallel()
	han := regexp.MustCompile(`\p{Han}`)
	noReader := cfg(nil, results{})
	noReader.Ledger = nil
	cases := map[string]home_options.Config{
		"no reader":    noReader,
		"empty reader": cfg(ledger{aliases: map[string]int{}}, results{}),
	}
	for name, c := range cases {
		m := card(t, c)
		texts := []string{}
		for _, k := range []string{"say", "subtitle"} {
			s, _ := m[k].(string)
			texts = append(texts, s)
		}
		for _, g := range m["gaps"].([]any) {
			s, _ := g.(map[string]any)["text"].(string)
			texts = append(texts, s)
		}
		for _, k := range []string{"sold_count_month", "premium_month_usd", "open_premium_usd", "max_loss_usd"} {
			s, _ := tileFigure(m, k)["text"].(string)
			texts = append(texts, s)
		}
		if len(texts) < 8 {
			t.Fatalf("%s: only %d texts", name, len(texts))
		}
		for _, s := range texts {
			if !han.MatchString(s) {
				t.Errorf("%s: text %q holds no Chinese character", name, s)
			}
		}
	}
}

// The caption of the closed series is Chinese in its words; the day text and the percent stay as they are.
func TestOptionsCardCaptionIsChinese(t *testing.T) {
	t.Parallel()
	p := compute.LedgerPosition{Currency: "USD", Status: "closed", OpenedOn: "2026-11-02", ClosedOn: "2026-11-04"}
	capOf := func(aliases map[string]int) string {
		c := card(t, cfg(ledger{aliases: aliases}, results{sections: []compute.ResultSection{sold("1234.5000", "-15.2500", "0.324170")}}, p))
		return c["tiles"].(map[string]any)["premium_month_usd"].(map[string]any)["caption"].(string)
	}
	han := regexp.MustCompile(`\p{Han}`)
	for _, aliases := range []map[string]int{{"a": 1}, {"a": 1, "b": 1, "c": 1}} {
		got := capOf(aliases)
		if !han.MatchString(got) || !strings.Contains(got, "Ledger as of") || !strings.Contains(got, "32.4%") {
			t.Errorf("%d aliases: caption = %q", len(aliases), got)
		}
	}
	three := capOf(map[string]int{"a": 1, "b": 1, "c": 1})
	if !strings.Contains(three, "结果页只显示一个账户") || strings.Contains(three, "the Result page shows one account") {
		t.Errorf("three aliases: caption = %q", three)
	}
}

// ptrLedger is a reader that dereferences its receiver, as a store handle does.
type ptrLedger struct{ aliases []string }

func (l *ptrLedger) FlexTradeRows(context.Context, string) ([]store.FlexTradeRow, error) {
	return nil, nil
}

func (l *ptrLedger) LatestOkFetch(context.Context, string, string) (store.FlexFetchRecord, bool, error) {
	return store.FlexFetchRecord{}, false, nil
}

func (l *ptrLedger) StoredAliases(context.Context) ([]string, error) { return l.aliases, nil }

// A Ledger that holds a nil pointer is a missing reader: the member block shows its gap and does not panic.
func TestReplayNilLedger(t *testing.T) {
	t.Parallel()
	var l *ptrLedger
	allGaps(t, card(t, cfg(l, results{})), "期权账本：尚未接入")
}

// A realized figure with more than two places is shown rounded to cents, not left out.
func TestRealizedWithSubCentPlacesIsRoundedInCaption(t *testing.T) {
	t.Parallel()
	c := card(t, okCfg(sold("1234.5000", "-15.2550", "0.324170")))
	got := c["tiles"].(map[string]any)["premium_month_usd"].(map[string]any)["caption"].(string)
	if !strings.Contains(got, "已实现 −$15.26;") {
		t.Fatalf("caption = %q", got)
	}
	if s := c["premium_series_caption"].(string); strings.Contains(s, "分列") {
		t.Fatalf("series caption = %q", s)
	}
}
