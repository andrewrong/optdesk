package home_options_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/compute/optionresult"
	"github.com/andrewrong/optdesk/internal/compute/pagefig"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/pages/home_options"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
	"github.com/andrewrong/optdesk/internal/store"
)

const day = "2026-11-30"

var (
	zone      = time.FixedZone("CST", 8*3600)
	generated = time.Date(2026, 11, 30, 22, 0, 0, 0, zone) // Monday 09:00 New York
	quotedAt  = time.Date(2026, 11, 30, 13, 30, 0, 0, time.UTC)
)

// ledger is a fake reader: one alias with one row per transaction id of txs; the attributes carry the Flex rate.
type ledger struct {
	aliases  []string
	flexRate map[string]string // transaction id -> fxRateToBase
	recorded time.Time         // RecordedAt of every row: the import time
	err      error
}

func (l ledger) FlexTradeRows(_ context.Context, alias string) ([]store.FlexTradeRow, error) {
	if l.err != nil {
		return nil, l.err
	}
	rows := []store.FlexTradeRow{}
	for tx, r := range l.flexRate {
		attrs, _ := json.Marshal(map[string]string{"fxRateToBase": r})
		rows = append(rows, store.FlexTradeRow{Alias: alias, TransactionID: tx, Revision: 1, Attributes: string(attrs), RecordedAt: l.recorded})
	}
	if len(rows) == 0 {
		rows = append(rows, store.FlexTradeRow{Alias: alias, TransactionID: "x", Revision: 1, Attributes: "{}", RecordedAt: l.recorded})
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
	if l.aliases == nil {
		return []string{"main"}, nil
	}
	return l.aliases, nil
}

// replayer returns fixed positions whatever the trades are.
type replayer struct{ positions []compute.LedgerPosition }

func (r replayer) Replay(compute.LedgerInput, compute.LedgerParams) compute.LedgerResult {
	return compute.LedgerResult{RuleVersion: 1, Positions: r.positions}
}

type structures struct{ list []compute.Structure }

func (s structures) Evaluate(compute.StructureInput, compute.StructureParams) compute.StructureResult {
	return compute.StructureResult{Structures: s.list}
}

// fxStore is a fake rate reader.
type fxStore struct {
	latest map[string]contracts.FxRate
	daily  map[string][]contracts.FxRate
}

func (f fxStore) FxRates(_ context.Context, pair string, _, _ contracts.Day) ([]contracts.FxRate, error) {
	return f.daily[pair], nil
}

func (f fxStore) LatestFxRate(_ context.Context, pair string, _ contracts.Day) (contracts.FxRate, bool, error) {
	r, ok := f.latest[pair]
	return r, ok, nil
}

func rate(pair, value, rateDay string, quoted time.Time) contracts.FxRate {
	d, err := time.Parse("2006-01-02", rateDay)
	if err != nil {
		panic(err)
	}
	return contracts.FxRate{Pair: pair, Rate: value, RateDay: types.SerializableDate{Time: d}, QuotedAt: quoted}
}

func jpyBook(latestDay string) fxStore {
	return fxStore{
		latest: map[string]contracts.FxRate{"USDJPY": rate("USDJPY", "150", latestDay, quotedAt)},
		daily:  map[string][]contracts.FxRate{"USDJPY": {rate("USDJPY", "100", "2026-10-01", quotedAt), rate("USDJPY", "100", "2026-11-30", quotedAt)}},
	}
}

func lot(id, cur, qty, prem, comm, realized, status string, opened, closed contracts.Day, px string) compute.LedgerPosition {
	return compute.LedgerPosition{
		PositionID: id, Currency: cur, Quantity: qty, Multiplier: "100", PremiumIncome: prem, Commissions: comm,
		RealizedPnL: realized, Status: status, OpenedOn: opened, ClosedOn: closed,
		Fills: []compute.LedgerFill{{Day: opened, Action: "open", Quantity: qty, Price: px, Commission: comm}},
	}
}

// records is the testdata record set: a USD sold put closed in November, a USD one opened in November and
// still open, a JPY one opened in October and closed in November, a JPY one open, and a lone bought call.
func records() []compute.LedgerPosition {
	return []compute.LedgerPosition{
		lot("main:t1:1", "USD", "-1", "200.0000", "1.0000", "149.0000", "closed", "2026-11-03", "2026-11-20", "2.00"),
		lot("main:t2:1", "USD", "-2", "300.0000", "2.0000", "", "open", "2026-11-10", "", "1.50"),
		lot("main:t3:1", "JPY", "-1", "30000.0000", "100.0000", "20000.0000", "closed", "2026-10-05", "2026-11-25", "300"),
		lot("main:t4:1", "JPY", "-1", "15000.0000", "100.0000", "", "open", "2026-11-12", "", "150"),
		lot("main:t5:1", "USD", "1", "-50.0000", "1.0000", "", "open", "2026-11-13", "", "0.50"),
	}
}

func testStructures() []compute.Structure {
	mk := func(id, kind, ccy, loss string) compute.Structure {
		s := compute.Structure{ID: id, Kind: kind, Currency: ccy, Legs: []compute.StructureLeg{{PositionID: id, Quantity: "-1", OpenPrice: "1", Multiplier: "100"}}}
		s.Figures.MaxLoss = compute.FigureValue{Value: loss}
		return s
	}
	buy := mk("main:t5:1", "long_call", "USD", "-50")
	buy.Legs[0].Quantity = "1"
	return []compute.Structure{mk("main:t2:1", "short_put", "USD", "-1000"), mk("main:t4:1", "short_put", "JPY", "-100000"), buy}
}

func cfg(l store.OptionLedgerReader, fx *fxStore, ps ...compute.LedgerPosition) home_options.Config {
	c := home_options.Config{
		RunID: "run-test", BuildID: "build-test", Scope: "scope-test", Zone: zone, Ledger: l,
		Replay:     func() compute.OptionLedger { return replayer{ps} },
		Structures: func() compute.OptionStructures { return structures{testStructures()} },
		Tiles:      pagefig.NewOptionTiles,
		Income:     optionresult.NewIncome,
	}
	if fx != nil {
		c.Fx = *fx
	}
	return c
}

func okCfg() home_options.Config {
	f := jpyBook("2026-11-30")
	return cfg(ledger{flexRate: map[string]string{"t1": "1", "t3": "0.0070"}}, &f, records()...)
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

func cardOf(t *testing.T, c home_options.Config) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(build(t, c), &m); err != nil {
		t.Fatal(err)
	}
	return m["card"].(map[string]any)
}

func tileOf(c map[string]any, k string) map[string]any {
	return c["tiles"].(map[string]any)[k].(map[string]any)
}

func figOf(c map[string]any, k string) map[string]any { return tileOf(c, k)["figure"].(map[string]any) }

func captionOf(c map[string]any, k string) string { s, _ := tileOf(c, k)["caption"].(string); return s }

func income(ps []compute.LedgerPosition, fx fxStore, flex map[string]string) optionresult.Income {
	book := optionresult.FxBook{Latest: map[string]optionresult.FxQuote{}, Daily: map[string]map[contracts.Day]string{}}
	for p, r := range fx.latest {
		book.Latest[p] = optionresult.FxQuote{Rate: r.Rate, Day: contracts.Day(r.RateDay.Format("2006-01-02")), QuotedAt: r.QuotedAt}
	}
	for p, rows := range fx.daily {
		book.Daily[p] = map[contracts.Day]string{}
		for _, r := range rows {
			book.Daily[p][contracts.Day(r.RateDay.Format("2006-01-02"))] = r.Rate
		}
	}
	fm := map[string]string{}
	for _, p := range ps {
		fm[p.PositionID] = flex[strings.Split(p.PositionID, ":")[1]]
	}
	return (optionresult.OptionIncomeDefinition{}).Income(optionresult.IncomeInput{
		Positions: ps, FlexRate: fm, Structures: testStructures(),
		Pairs: fxpairs.Default(), FX: book, Now: generated,
	})
}

func seriesFig(c map[string]any, month, field string) map[string]any {
	for _, p := range c["premium_series_6m"].([]any) {
		m := p.(map[string]any)
		if m["month"] == month {
			return m[field].(map[string]any)
		}
	}
	return nil
}

// The cards and the chart are made from the one definition: every figure is the definition's, and the
// identities between them hold for the same record set.
func TestOptionIncomeDefinitionSingleSource(t *testing.T) {
	t.Parallel()
	c := cardOf(t, okCfg())
	f := jpyBook("2026-11-30")
	inc := income(records(), f, map[string]string{"t1": "1", "t3": "0.0070"})
	var want float64
	mustFloat(t, inc.OpenPremium, &want)
	if got := figOf(c, "open_premium_usd")["value"].(float64); diff(got, want) {
		t.Fatalf("open premium %v vs definition %s", got, inc.OpenPremium)
	}
	if v := figOf(c, "sold_count_month")["value"].(float64); int(v) != inc.Windows[0].SoldBatches {
		t.Fatalf("sold %v vs %d", v, inc.Windows[0].SoldBatches)
	}
}

func TestCardsAndChartAgree(t *testing.T) {
	t.Parallel()
	f := jpyBook("2026-11-30")
	inc := income(records(), f, map[string]string{"t1": "1", "t3": "0.0070"})
	ytd := inc.Windows[1]
	// Identity 1: the months of the year add up to the YTD realized and closed premium.
	sumR, sumP := 0.0, 0.0
	for _, m := range inc.Months {
		var r, p float64
		mustFloat(t, m.Realized, &r)
		mustFloat(t, m.ClosedPremium, &p)
		sumR, sumP = sumR+r, sumP+p
	}
	var wantR, wantP float64
	mustFloat(t, ytd.Realized, &wantR)
	mustFloat(t, ytd.ClosedPremium, &wantP)
	if diff(sumR, wantR) || diff(sumP, wantP) {
		t.Fatalf("months %v/%v vs ytd %v/%v", sumR, sumP, wantR, wantP)
	}
	// Identity 2: the page's chart and tile show the definition's numbers.
	c := cardOf(t, okCfg())
	nov := seriesFig(c, "2026-11", "closed")
	var novR float64
	mustFloat(t, inc.Months[len(inc.Months)-1].Realized, &novR)
	if got := nov["value"].(float64); diff(got, novR) {
		t.Fatalf("chart %v vs definition %v", got, novR)
	}
	prem := figOf(c, "premium_month_usd")["value"].(float64)
	if diff(prem, wantP) {
		t.Fatalf("closed premium tile %v vs %v", prem, wantP)
	}
	// Identity 3: opening batches: the month's sold batches are within the YTD's; the lone buy is not sold.
	if inc.Windows[0].SoldBatches > ytd.SoldBatches || inc.Windows[0].SoldBatches != 3 {
		t.Fatalf("windows %+v / %+v", inc.Windows[0], ytd)
	}
}

func mustFloat(t *testing.T, s string, out *float64) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), out); err != nil {
		t.Fatal(err)
	}
}

func diff(a, b float64) bool { return a-b > 0.005 || b-a > 0.005 }

func TestRealizedShown(t *testing.T) {
	t.Parallel()
	c := cardOf(t, okCfg())
	capText := captionOf(c, "premium_month_usd")
	// USD 149 + JPY 20000 at the open-day rate 100 = 200 -> 349; kept share of the sold: 349 / (199 + 299) = 70.1%
	for _, want := range []string{"已实现 +$349.00", "留存比例 70.1%", "本月已实现 +$349.00"} {
		if !strings.Contains(capText, want) {
			t.Fatalf("caption %q lacks %q", capText, want)
		}
	}
}

func TestRealizedWithSubCentPlacesShown(t *testing.T) {
	t.Parallel()
	f := jpyBook("2026-11-30")
	c := cardOf(t, cfg(ledger{}, &f, lot("main:t9:1", "USD", "-1", "100.0000", "0.0000", "100.0049", "closed", "2026-11-03", "2026-11-20", "1")))
	if capText := captionOf(c, "premium_month_usd"); !strings.Contains(capText, "已实现 +$100.00") {
		t.Fatalf("caption %q", capText)
	}
}

func TestMonthlyClosedPnL(t *testing.T) {
	t.Parallel()
	c := cardOf(t, okCfg())
	nov := seriesFig(c, "2026-11", "closed")
	if nov["kind"] != "value" || nov["text"] != "+$349.00" {
		t.Fatalf("november %v", nov)
	}
	if seriesFig(c, "2026-10", "closed")["kind"] != "gap" {
		t.Fatalf("a month without a close is a gap: %v", seriesFig(c, "2026-10", "closed"))
	}
}

func TestCaptionsMatchDefinition(t *testing.T) {
	t.Parallel()
	c := cardOf(t, okCfg())
	basis := blockapi.IncomeBasis
	if !strings.Contains(c["premium_series_caption"].(string), basis) {
		t.Fatalf("series caption %q lacks the basis %q", c["premium_series_caption"], basis)
	}
	found := false
	for _, n := range c["notes"].([]any) {
		found = found || strings.Contains(n.(string), basis)
	}
	if !found {
		t.Fatalf("notes %v lack the basis", c["notes"])
	}
	if !strings.Contains(c["premium_series_caption"].(string), "账户 main") {
		t.Fatalf("accounts missing: %q", c["premium_series_caption"])
	}
	if !strings.Contains(captionOf(c, "sold_count_month"), "开仓批次") || c["premium_series_text"] != "Closed premium" {
		t.Fatalf("unit or name: %q / %v", captionOf(c, "sold_count_month"), c["premium_series_text"])
	}
}

func TestDateLabelsLedgerAsOfIsLatestTradeDay(t *testing.T) {
	t.Parallel()
	f := jpyBook("2026-11-30")
	l := ledger{recorded: time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)} // imported 12-01
	c := cardOf(t, cfg(l, &f, lot("main:t1:1", "USD", "-1", "100.0000", "0", "", "open", "2026-11-30", "", "1")))
	if got := c["stale"].(map[string]any)["text"]; got != "Ledger as of 11-30" {
		t.Fatalf("stale text %v", got)
	}
	if !strings.Contains(captionOf(c, "open_premium_usd"), "Ledger as of 11-30") {
		t.Fatalf("caption %q", captionOf(c, "open_premium_usd"))
	}
}

func TestFxLatestRateUsed(t *testing.T) {
	t.Parallel()
	c := cardOf(t, okCfg())
	// open: USD 298 - 0 (the lone buy is out) + JPY (15000-100)/150 = 99.33 -> 397.33
	if got := figOf(c, "open_premium_usd")["text"]; got != "$397.33" {
		t.Fatalf("open premium %v", got)
	}
	// max loss: 1000 + 100000/150 = 1666.67 (the lone buy is out)
	if got := figOf(c, "max_loss_usd")["text"]; got != "$1,666.67" {
		t.Fatalf("max loss %v", got)
	}
}

func TestFxQuotedAtLabelled(t *testing.T) {
	t.Parallel()
	c := cardOf(t, okCfg())
	notes := strings.Join(toStrings(c["notes"]), "|")
	// 13:30 UTC is 21:30 in the page's zone
	for _, want := range []string{"USDJPY 汇率 150", "取价时间 2026-11-30 21:30", "汇率日 2026-11-30"} {
		if !strings.Contains(notes, want) {
			t.Fatalf("notes %q lack %q", notes, want)
		}
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestFxMissingGap(t *testing.T) {
	t.Parallel()
	c := cardOf(t, cfg(ledger{}, &fxStore{}, records()...))
	if got := figOf(c, "open_premium_usd")["value"]; got == nil {
		t.Fatal("USD pieces are still counted")
	}
	if !hasGap(c, "USDJPY 汇率缺失") {
		t.Fatalf("gaps %v", c["gaps"])
	}
	if got := captionOf(c, "open_premium_usd"); !strings.Contains(got, "未计入") {
		t.Fatalf("caption %q", got)
	}
}

func TestFxStaleGap(t *testing.T) {
	t.Parallel()
	f := jpyBook("2026-11-20") // generated is Monday 09:00 New York; the newest FX trading day is 11-30
	c := cardOf(t, cfg(ledger{}, &f, records()...))
	if !hasGap(c, "早于最近一个外汇交易日") {
		t.Fatalf("gaps %v", c["gaps"])
	}
}

func hasGap(c map[string]any, part string) bool {
	for _, g := range c["gaps"].([]any) {
		if strings.Contains(g.(map[string]any)["text"].(string), part) {
			return true
		}
	}
	return false
}

func TestReviewCountShown(t *testing.T) {
	t.Parallel()
	f := jpyBook("2026-11-30")
	c := okCfg()
	c.Replay = func() compute.OptionLedger { return reviewReplayer{replayer{records()}} }
	c.Fx = f
	if !hasGap(cardOf(t, c), "2 条账本记录待复核") {
		t.Fatalf("no review line")
	}
}

type reviewReplayer struct{ replayer }

func (r reviewReplayer) Replay(in compute.LedgerInput, p compute.LedgerParams) compute.LedgerResult {
	res := r.replayer.Replay(in, p)
	res.Unresolved, res.Review = []string{"u"}, []string{"r"}
	return res
}

func TestNoReaderAndEmptyAndErrors(t *testing.T) {
	t.Parallel()
	nilReader := home_options.Config{RunID: "r", BuildID: "b", Scope: "s", Zone: zone}
	c := cardOf(t, nilReader)
	if figOf(c, "open_premium_usd")["kind"] != "gap" || !hasGap(c, "尚未接入") {
		t.Fatalf("%v", c)
	}
	if _, err := home_options.Build(context.Background(), cfg(ledger{err: errors.New("boom")}, nil), day, generated); err == nil {
		t.Fatal("ledger error must be an error")
	}
	bad := okCfg()
	bad.Zone = nil
	if _, err := home_options.Build(context.Background(), bad, day, generated); err == nil {
		t.Fatal("nil zone must be an error")
	}
}
