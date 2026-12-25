package risk_page_test

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/pagefig"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/pagestest"
	"github.com/andrewrong/optdesk/internal/pages/risk_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

var update = flag.Bool("update", false, "rewrite the golden file")

var (
	zone = time.FixedZone("owner", 8*3600)
	at   = time.Date(2026, 11, 10, 2, 0, 0, 0, time.UTC)
)

const day = contracts.Day("2026-11-10")

type fakeAccount struct {
	store.AccountReader
	rows map[string][]store.Position // by session day
}

func (f fakeAccount) Positions(_ context.Context, _, d string) ([]store.Position, error) {
	return f.rows[d], nil
}

type fakeLedger struct{}

func (fakeLedger) FlexTradeRows(context.Context, string) ([]store.FlexTradeRow, error) {
	return []store.FlexTradeRow{{TransactionID: "t1", Revision: 1, Attributes: `{"symbol":"AAA"}`, RecordedAt: at}}, nil
}
func (fakeLedger) LatestOkFetch(context.Context, string, string) (store.FlexFetchRecord, bool, error) {
	return store.FlexFetchRecord{}, false, nil
}
func (fakeLedger) StoredAliases(context.Context) ([]string, error) { return nil, nil }

type fakeSessions struct{}

func (fakeSessions) SessionDays(_ context.Context, _ string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	f, _ := time.Parse("2006-01-02", string(from))
	e, _ := time.Parse("2006-01-02", string(to))
	var out []contracts.SessionDay
	for d := f; !d.After(e); d = d.AddDate(0, 0, 1) {
		out = append(out, contracts.SessionDay{CalendarID: "XNYS", SessionDay: types.SerializableDate{Time: d},
			IsSession: d.Weekday() != time.Saturday && d.Weekday() != time.Sunday})
	}
	return out, nil
}

type replayer struct{}

func (replayer) Replay(compute.LedgerInput, compute.LedgerParams) compute.LedgerResult {
	return compute.LedgerResult{}
}

// structures answers with the given structures whatever the input; seen, when set, receives the input.
type structures struct {
	res  compute.StructureResult
	seen *compute.StructureInput
}

func (s structures) Evaluate(in compute.StructureInput, _ compute.StructureParams) compute.StructureResult {
	if s.seen != nil {
		*s.seen = in
	}
	return s.res
}

func opt(sym, right, strike, expiry, qty string) store.Position {
	return store.Position{Symbol: sym, SecType: "option", Right: right, Strike: strike, Expiry: expiry, Currency: "USD",
		Quantity: qty, CapturedAt: time.Date(2026, 11, 10, 1, 0, 0, 0, time.UTC)}
}

func structure(under, cur, expiry, delta, vega string) compute.Structure {
	return compute.Structure{
		Underlying: under, Currency: cur, Kind: "short_put",
		Legs: []compute.StructureLeg{{Expiry: "2027-01-15"}, {Expiry: expiry}},
		Greeks: compute.GreekSet{
			Delta: compute.FigureValue{Value: delta}, Vega: compute.FigureValue{Value: vega},
		},
	}
}

func stk(sym string, id int64, qty, cur string) store.Position {
	return store.Position{Symbol: sym, SecType: "stock", Currency: cur, ConID: id, Quantity: qty,
		CapturedAt: time.Date(2026, 11, 10, 1, 0, 0, 0, time.UTC)}
}

func okConfig(res compute.StructureResult, stocks ...store.Position) risk_page.Config {
	return risk_page.Config{
		RunID: "run1", BuildID: "b1", Zone: zone, Aliases: []string{"main", "wife"},
		Account:  fakeAccount{rows: map[string][]store.Position{"2026-11-10": stocks}},
		Ledger:   fakeLedger{},
		Sessions: fakeSessions{},
		Ledgers:  func() compute.OptionLedger { return replayer{} },
		Holdings: pagefig.NewHoldings, Structures: func() compute.OptionStructures { return structures{res: res} },
	}
}

func defaultConfig() risk_page.Config {
	return withSpot(okConfig(compute.StructureResult{Structures: []compute.Structure{
		structure("AAA", "USD", "2026-12-18", "-30.5", "12.25"),
		structure("BBB", "USD", "2026-12-18", "-10.004", "3.5"),
	}}, stk("AAA", 1, "100", "USD"), stk("BBB", 2, "50", "USD")), "AAA", "BBB")
}

func build(t *testing.T, c risk_page.Config, alias string) (map[string]any, []byte) {
	t.Helper()
	b, err := risk_page.NewPage(c, alias).Build(context.Background(), nil, day, at)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	validate(t, b)
	return m, b
}

func validate(t *testing.T, b []byte) {
	t.Helper()
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	c.UseLoader(pagestest.FileLoader{})
	s, err := c.Compile("https://optdesk.invalid/schemas/page.household_risk.v1.json")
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

func block(m map[string]any, name string) map[string]any { b, _ := m[name].(map[string]any); return b }

func TestGolden(t *testing.T) {
	t.Parallel()
	_, b := build(t, defaultConfig(), "main")
	var out bytes.Buffer
	if err := json.Indent(&out, b, "", "  "); err != nil {
		t.Fatal(err)
	}
	out.WriteByte('\n')
	path := filepath.Join("testdata", "ok.golden.json")
	if *update {
		if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), want) {
		t.Fatalf("page differs from %s:\n%s", path, out.String())
	}
}

func TestDeltaByUnderlyingVegaByExpiry(t *testing.T) {
	t.Parallel()
	m, _ := build(t, defaultConfig(), "")
	if m["run_status"] != "partial" || m["scope"] != "main" {
		t.Fatalf("status/scope = %v/%v", m["run_status"], m["scope"])
	}
	// AAA: (100 - 30.5) x 10 = 695.00; BBB: (50 - 10.004) x 10 = 399.96; total 1094.96; spot 10 each
	want := map[string]string{"AAA　股数 Delta +69.50": "$695.00；每 1% 约 $6.95", "BBB　股数 Delta +40.00": "$399.96；每 1% 约 $4.00"}
	rows := block(m, "delta")["rows"].([]any)
	if len(rows) != 2 {
		t.Fatalf("delta rows = %v", rows)
	}
	for _, r := range rows {
		row := r.(map[string]any)
		cell := row["delta"].(map[string]any)
		if cell["text"] != want[row["name"].(string)] {
			t.Errorf("%v delta = %v", row["name"], cell)
		}
	}
	if tot := block(m, "delta")["total"].(map[string]any); tot["value"] != 1094.96 {
		t.Errorf("delta total = %v", tot)
	}
	// one expiry: the nearest leg of each structure, 15.75 in all
	vrows := block(m, "vega")["rows"].([]any)
	if len(vrows) != 1 || vrows[0].(map[string]any)["expiry_text"] != "2026-12-18" {
		t.Fatalf("vega rows = %v", vrows)
	}
	if v := block(m, "vega")["total"].(map[string]any); v["value"] != 15.75 || v["unit"] != "usd_per_vol_point" {
		t.Errorf("vega total = %v", v)
	}
}

func TestNotBuiltBlocks(t *testing.T) {
	t.Parallel()
	m, _ := build(t, defaultConfig(), "main")
	for _, name := range []string{"beta_delta", "sigma"} {
		b := block(m, name)
		if g := b["gap"].(map[string]any); g["reason"] != "not_built" || g["text"] == "" {
			t.Errorf("%s gap = %v", name, g)
		}
		if len(b["rows"].([]any)) != 0 {
			t.Errorf("%s has rows", name)
		}
	}
	n := 0
	for _, g := range m["gaps"].([]any) {
		if g.(map[string]any)["reason"] == "not_built" {
			n++
		}
	}
	if n != 3 {
		t.Errorf("page gaps with not_built = %d, want 3 (beta_delta, sigma, standard_metrics)", n)
	}
}

func TestNilReaderIsGapPage(t *testing.T) {
	t.Parallel()
	c := defaultConfig()
	c.Account = nil
	m, _ := build(t, c, "main")
	if m["run_status"] != "failed" || block(m, "delta")["gap"].(map[string]any)["reason"] != "no_reader" {
		t.Fatalf("page = %v", m)
	}
	c = defaultConfig()
	c.Holdings = nil
	if m, _ := build(t, c, "main"); block(m, "vega")["gap"].(map[string]any)["reason"] != "no_reader" {
		t.Fatalf("nil Holdings: %v", m)
	}
}

func TestNoCaptureIsNoData(t *testing.T) {
	t.Parallel()
	c := okConfig(compute.StructureResult{})
	m, _ := build(t, c, "main")
	if g := block(m, "delta")["gap"].(map[string]any); g["reason"] != "no_data" {
		t.Fatalf("gap = %v", g)
	}
	if g := block(m, "beta_delta")["gap"].(map[string]any); g["reason"] != "no_data" {
		t.Fatalf("beta gap = %v", g)
	}
}

func TestUnknownAliasIsNoData(t *testing.T) {
	t.Parallel()
	for _, alias := range []string{"stranger", "bad alias!"} {
		m, _ := build(t, defaultConfig(), alias)
		if block(m, "delta")["gap"].(map[string]any)["reason"] != "no_data" || m["scope"] == "bad alias!" {
			t.Fatalf("%q: %v", alias, m)
		}
	}
}

func TestForeignStockCountedInDelta(t *testing.T) {
	t.Parallel()
	c := withSpot(okConfig(compute.StructureResult{Structures: []compute.Structure{
		structure("AAA", "USD", "2026-12-18", "-30.5", "12.25"),
		structure("JJJ", "JPY", "2026-12-18", "-1", "1"),
	}}, stk("AAA", 1, "100", "USD"), stk("JJJ", 3, "10", "JPY")), "AAA", "JJJ")
	m, _ := build(t, c, "main")
	d := block(m, "delta")
	if d["gap"] != nil || d["total"].(map[string]any)["text"] != "$695.00；计入 1 只，缺 1 只" {
		t.Fatalf("delta = %v", d)
	}
	if len(d["rows"].([]any)) != 2 {
		t.Fatalf("rows = %v", d["rows"])
	}
	if v := block(m, "vega"); v["total"] != nil || v["gap"].(map[string]any)["reason"] != "unsupported_currency" {
		t.Fatalf("without a rate the vega total must be the gap unsupported_currency: %v", v)
	}
	c.Fx = fxOf{rate: "150"}
	m, _ = build(t, c, "main")
	// 12.25 USD + 1 JPY / 150 = 12.25666..., the Vega of the JPY structure divided by the stored rate.
	if v := block(m, "vega"); v["gap"] != nil || len(v["rows"].([]any)) != 1 || v["total"] == nil {
		t.Fatalf("with a rate the JPY structure counts in vega: %v", v)
	}
	// the yen Delta of 90 is 0.60 dollars at the rate 150.
	if d := block(m, "delta"); d["total"].(map[string]any)["value"] != 695.6 {
		t.Fatalf("delta = %v", d)
	}
}

func TestDeltaTotalLeavesYenWithoutRate(t *testing.T) {
	t.Parallel()
	c := withSpot(okConfig(compute.StructureResult{Structures: []compute.Structure{
		structure("AAA", "USD", "2026-12-18", "-30.5", "12.25"),
		structure("JJJ", "JPY", "2026-12-18", "-1", "1"),
	}}, stk("AAA", 1, "100", "USD"), stk("JJJ", 3, "10", "JPY")), "AAA", "JJJ")
	m, _ := build(t, c, "main")
	d := block(m, "delta")
	for _, r := range d["rows"].([]any) {
		row := r.(map[string]any)
		cell := row["delta"].(map[string]any)
		if row["name"] == "JJJ　股数 Delta +9.00" && (cell["text"] != "¥90；每 1% 约 ¥1" || cell["currency"] != "JPY") {
			t.Errorf("JPY row = %v", cell)
		}
	}
	tot := d["total"].(map[string]any)
	if tot["text"] != "$695.00；计入 1 只，缺 1 只" || tot["currency"] != "USD" || tot["value"] != 695.0 {
		t.Errorf("total = %v", tot)
	}
}

type fxOf struct {
	bar.FxRateReader
	rate string
}

func (f fxOf) LatestFxRate(_ context.Context, pair string, _ contracts.Day) (contracts.FxRate, bool, error) {
	if f.rate == "" || pair != "USDJPY" {
		return contracts.FxRate{}, false, nil
	}
	return contracts.FxRate{Pair: pair, Rate: f.rate}, true, nil
}

// stockIDsOf answers each name with the given rows.
type stockIDsOf []store.InstrumentName

func (s stockIDsOf) StockIDs(context.Context, []string) ([]store.InstrumentName, error) {
	return s, nil
}

// eodByID answers only for the underlying ids it holds rows for, as the store filters on underlying_id.
type eodByID struct {
	rows  map[int64][]contracts.OptionEod
	asked *[]int64
}

func (e eodByID) OptionEod(_ context.Context, id int64, _, _ contracts.Day) ([]contracts.OptionEod, error) {
	if e.asked != nil {
		*e.asked = append(*e.asked, id)
	}
	return e.rows[id], nil
}

func gapStructure(under string) compute.Structure {
	s := structure(under, "USD", "2026-12-18", "", "")
	s.Greeks = compute.GreekSet{Delta: compute.FigureValue{Gap: "missing_quote"}, Vega: compute.FigureValue{Gap: "missing_quote"}}
	return s
}

func TestGreekGapGivesMissingInput(t *testing.T) {
	t.Parallel()
	m, _ := build(t, withSpot(okConfig(compute.StructureResult{Structures: []compute.Structure{gapStructure("AAA")}}, stk("AAA", 1, "100", "USD")), "AAA"), "main")
	d := block(m, "delta")
	if d["gap"] != nil || d["total"] == nil || len(d["rows"].([]any)) != 1 {
		t.Fatalf("delta = %v", d)
	}
	v := block(m, "vega")
	if g, _ := v["gap"].(map[string]any); v["total"] != nil || len(v["rows"].([]any)) != 0 || g == nil || g["text"] != "没有期权组合计入 Vega" {
		t.Fatalf("vega = %v", v)
	}
	if len(m["notes"].([]any)) != 1 {
		t.Fatalf("notes = %v", m["notes"])
	}
}

func TestGapStructureLeftOutOthersKept(t *testing.T) {
	t.Parallel()
	c := withSpot(okConfig(compute.StructureResult{Structures: []compute.Structure{
		structure("AAA", "USD", "2026-12-18", "-30.5", "12.25"), gapStructure("BBB"),
	}}, stk("AAA", 1, "100", "USD")), "AAA")
	m, _ := build(t, c, "main")
	d := block(m, "delta")
	if d["total"] == nil || d["gap"] != nil || len(d["rows"].([]any)) != 1 {
		t.Fatalf("delta = %v", d)
	}
	v := block(m, "vega")
	if v["total"].(map[string]any)["value"] != 12.25 || len(v["rows"].([]any)) != 1 {
		t.Fatalf("vega = %v", v)
	}
	notes := m["notes"].([]any)
	if len(notes) != 1 || !strings.Contains(notes[0].(string), "1") {
		t.Fatalf("notes = %v", notes)
	}
	m, _ = build(t, defaultConfig(), "main")
	if len(m["notes"].([]any)) != 0 {
		t.Fatalf("notes without a gap structure = %v", m["notes"])
	}
}

func TestNoZoneIsError(t *testing.T) {
	t.Parallel()
	c := defaultConfig()
	c.Zone = nil
	if _, err := risk_page.NewPage(c, "main").Build(context.Background(), nil, day, at); err == nil {
		t.Fatal("no error")
	}
}

func TestMeta(t *testing.T) {
	t.Parallel()
	p := risk_page.NewPage(defaultConfig(), "")
	if p.Meta.Name != "household_risk" || p.Meta.Schema != "page.household_risk.v1" {
		t.Fatalf("meta = %+v", p.Meta)
	}
}

func TestOldCaptureIsStaleInput(t *testing.T) {
	t.Parallel()
	c := defaultConfig()
	old := stk("AAA", 1, "100", "USD")
	c.Account = fakeAccount{rows: map[string][]store.Position{"2026-11-02": {old}}} // 6 sessions before day
	m, _ := build(t, c, "main")
	if g := block(m, "delta")["gap"].(map[string]any); g["reason"] != "stale_input" {
		t.Fatalf("gap = %v, want stale_input", g)
	}
}

func TestStructureWithoutExpiryIsNoted(t *testing.T) {
	t.Parallel()
	s := structure("AAA", "USD", "", "-1", "1")
	s.Legs = nil
	m, _ := build(t, okConfig(compute.StructureResult{Structures: []compute.Structure{s}}, stk("AAA", 1, "100", "USD")), "main")
	if len(m["notes"].([]any)) != 1 {
		t.Fatalf("notes = %v", m["notes"])
	}
}

// TestStoredWordsStockAndOption: the account store holds sec_type stock and option; the page reads both.
func TestStoredWordsStockAndOption(t *testing.T) {
	t.Parallel()
	var seen compute.StructureInput
	c := okConfig(compute.StructureResult{Structures: []compute.Structure{
		structure("AAA", "USD", "2026-12-18", "-30.5", "12.25"),
	}}, stk("AAA", 1, "100", "USD"), opt("AAA", "put", "95", "2026-12-18", "-1"))
	c.Structures = func() compute.OptionStructures {
		return structures{res: compute.StructureResult{Structures: []compute.Structure{
			structure("AAA", "USD", "2026-12-18", "-30.5", "12.25"),
		}}, seen: &seen}
	}
	m, _ := build(t, withSpot(c, "AAA"), "main")
	if len(seen.Held) != 1 || seen.Held[0].Underlying != "AAA" || seen.Held[0].Right != "P" || seen.Held[0].Expiry != "2026-12-18" {
		t.Fatalf("held options = %+v", seen.Held)
	}
	drows := block(m, "delta")["rows"].([]any)
	if len(drows) != 1 || drows[0].(map[string]any)["name"] != "AAA　股数 Delta +69.50" {
		t.Fatalf("delta rows = %v", drows)
	}
	vrows := block(m, "vega")["rows"].([]any)
	if len(vrows) != 1 {
		t.Fatalf("vega rows = %v", vrows)
	}
	if vrows[0].(map[string]any)["expiry_text"] != "2026-12-18" {
		t.Fatalf("vega rows = %v", vrows)
	}
}

func TestEmptyVegaBlockNamesItsGap(t *testing.T) {
	t.Parallel()
	cases := map[string]compute.StructureResult{
		"no structure": {},
	}
	for name, res := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m, _ := build(t, okConfig(res, stk("AAA", 1, "100", "USD")), "main")
			v := block(m, "vega")
			if len(v["rows"].([]any)) != 0 || v["total"] != nil {
				t.Fatalf("vega = %v", v)
			}
			g, _ := v["gap"].(map[string]any)
			if g["reason"] != "no_data" || g["text"] != "没有期权组合计入 Vega" {
				t.Fatalf("vega gap = %v", v["gap"])
			}
			found := false
			for _, pg := range m["gaps"].([]any) {
				if pg.(map[string]any)["text"] == "按到期日的 Vega: 没有期权组合计入 Vega" {
					found = true
				}
			}
			if !found {
				t.Fatalf("page gaps = %v", m["gaps"])
			}
		})
	}
}

type eodRows []contracts.OptionEod

func (e eodRows) OptionEod(context.Context, int64, contracts.Day, contracts.Day) ([]contracts.OptionEod, error) {
	return e, nil
}

type termsOf struct{}

func (termsOf) OptionTerms(_ context.Context, ids []int64) ([]store.OptionTerms, error) {
	var out []store.OptionTerms
	for _, id := range ids {
		out = append(out, store.OptionTerms{InstrumentID: id, Right: "P", Strike: "100", ExpirationDate: "2026-12-18"})
	}
	return out, nil
}

type openReplayer struct{}

func (openReplayer) Replay(compute.LedgerInput, compute.LedgerParams) compute.LedgerResult {
	return compute.LedgerResult{Positions: []compute.LedgerPosition{{Underlying: "AAA", Status: "open"}}}
}

type barsOf struct {
	rows []contracts.PriceBar
	err  error
}

func (b barsOf) PriceBars(context.Context, int64, string, contracts.Day, contracts.Day) ([]contracts.PriceBar, error) {
	return b.rows, b.err
}

func closeConfig(seen *compute.StructureInput, bars barsOf) risk_page.Config {
	c := okConfig(compute.StructureResult{}, stk("AAA", 1, "100", "USD"))
	c.Ledgers = func() compute.OptionLedger { return openReplayer{} }
	c.Structures = func() compute.OptionStructures { return structures{seen: seen} }
	c.Terms = termsOf{}
	c.StockIDs = stockIDsOf{{InstrumentID: 2080, Type: "stock", Name: "AAA"}}
	c.Bars = bars
	return c
}

func TestRiskQuotesUsePickedClose(t *testing.T) {
	t.Parallel()
	sd := func(d string) types.SerializableDate {
		tm, _ := time.Parse("2006-01-02", d)
		return types.SerializableDate{Time: tm}
	}
	p1, p2 := 91.5, 93.25
	rows := eodRows{
		{InstrumentID: 11, SessionDay: sd("2026-11-09"), UnderlyingPrice: &p1},
		{InstrumentID: 11, SessionDay: sd("2026-11-10"), UnderlyingPrice: &p2},
		{InstrumentID: 12, SessionDay: sd("2026-11-09"), UnderlyingPrice: &p1},
	}
	var seen compute.StructureInput
	c := closeConfig(&seen, barsOf{rows: []contracts.PriceBar{{SessionDay: sd("2026-11-10"), Close: "94.1"}}})
	c.Eod = rows
	build(t, c, "main")
	if len(seen.Quotes) != 2 {
		t.Fatalf("quotes = %+v", seen.Quotes)
	}
	for _, q := range seen.Quotes {
		if q.UnderlyingClose != "94.1" {
			t.Errorf("close of %s = %q, want the bar 94.1", q.Right, q.UnderlyingClose)
		}
	}
	c.Bars = nil
	build(t, c, "main")
	for _, q := range seen.Quotes {
		if q.UnderlyingClose != "93.25" {
			t.Errorf("without bars close = %q, want the print 93.25", q.UnderlyingClose)
		}
	}
}

func TestRiskBarsErrorNamesPage(t *testing.T) {
	t.Parallel()
	var seen compute.StructureInput
	p := 90.0
	c := closeConfig(&seen, barsOf{err: context.DeadlineExceeded})
	c.Eod = eodRows{{InstrumentID: 11, UnderlyingPrice: &p}}
	_, err := risk_page.NewPage(c, "main").Build(context.Background(), nil, day, at)
	if err == nil || !strings.Contains(err.Error(), "risk_page") {
		t.Fatalf("err = %v", err)
	}
}

func TestQuotesUseStockInstrumentID(t *testing.T) {
	t.Parallel()
	d := 0.4
	row := contracts.OptionEod{InstrumentID: 11, Delta: &d}
	cases := map[string]struct {
		ids  risk_page.StockIDReader
		rows map[int64][]contracts.OptionEod
		want int
	}{
		"stored under the stock instrument id": {stockIDsOf{{InstrumentID: 2080, Type: "stock", Name: "AAA"}}, map[int64][]contracts.OptionEod{2080: {row}}, 1},
		"stored under the con_id":              {stockIDsOf{{InstrumentID: 2080, Type: "stock", Name: "AAA"}}, map[int64][]contracts.OptionEod{1: {row}}, 0},
		"no row for the name":                  {stockIDsOf{}, map[int64][]contracts.OptionEod{2080: {row}}, 0},
		"two rows for the name": {stockIDsOf{{InstrumentID: 2080, Name: "AAA"}, {InstrumentID: 2081, Name: "AAA"}},
			map[int64][]contracts.OptionEod{2080: {row}, 2081: {row}}, 0},
		"no reader": {nil, map[int64][]contracts.OptionEod{2080: {row}}, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var seen compute.StructureInput
			var asked []int64
			c := closeConfig(&seen, barsOf{})
			c.Eod = eodByID{rows: tc.rows, asked: &asked}
			c.StockIDs = tc.ids
			build(t, c, "main")
			if len(seen.Quotes) != tc.want {
				t.Fatalf("quotes = %+v, want %d", seen.Quotes, tc.want)
			}
			for _, id := range asked {
				if id == 1 {
					t.Fatalf("OptionEod asked with the con_id of the capture")
				}
			}
		})
	}
}

func TestRiskTitleNewNamesAccount(t *testing.T) {
	t.Parallel()
	const want = "账户风险（账户 main）"
	ok, _ := build(t, defaultConfig(), "main")
	if ok["title"] != want {
		t.Fatalf("ok page title = %v, want %q", ok["title"], want)
	}
	c := defaultConfig()
	c.Account = nil
	gapPage, _ := build(t, c, "main")
	if gapPage["title"] != want {
		t.Fatalf("gap page title = %v, want %q", gapPage["title"], want)
	}
}

func TestRiskTextsChinese(t *testing.T) {
	t.Parallel()
	english := regexp.MustCompile(`[A-Za-z]+(?: [A-Za-z]+){2,}`)
	ok, _ := build(t, defaultConfig(), "main")
	if d := block(ok, "delta"); d["title"] != "按标的的美元 Delta（等值股票市值）" {
		t.Errorf("delta title = %v", d["title"])
	}
	if ok["vega_title"] != "按到期日的 Vega" {
		t.Errorf("vega_title = %v", ok["vega_title"])
	}
	for _, name := range []string{"delta", "vega"} {
		mean, _ := block(ok, name)["meaning"].(string)
		if mean == "" || english.MatchString(mean) {
			t.Errorf("%s meaning = %q", name, mean)
		}
	}
	if mean := block(ok, "delta")["meaning"].(string); !strings.Contains(mean, "标的涨 1%") || !strings.Contains(mean, "股数 Delta") {
		t.Errorf("delta meaning = %q", mean)
	}
	if mean := block(ok, "vega")["meaning"].(string); !strings.Contains(mean, "1 个点") {
		t.Errorf("vega meaning = %q", mean)
	}

	noCap, _ := build(t, okConfig(compute.StructureResult{}), "main")
	if g := block(noCap, "vega")["gap"].(map[string]any); g["text"] != "该账户还没有采集" {
		t.Errorf("no-capture vega gap = %v", g)
	}
	noOpt, _ := build(t, okConfig(compute.StructureResult{}, stk("AAA", 1, "100", "USD")), "main")
	if g := block(noOpt, "vega")["gap"].(map[string]any); g["text"] != "没有期权组合计入 Vega" {
		t.Errorf("no-structure vega gap = %v", g)
	}

	c := defaultConfig()
	c.Account = fakeAccount{rows: map[string][]store.Position{"2026-11-02": {stk("AAA", 1, "100", "USD")}}}
	stale, _ := build(t, c, "main")
	if s, _ := stale["sentence"].(string); !strings.HasPrefix(s, "最新采集太旧") {
		t.Errorf("stale sentence = %q", stale["sentence"])
	}
}

func TestDeltaGapLineKeepsOtherCurrencyTotal(t *testing.T) {
	t.Parallel()
	c := withSpot(okConfig(compute.StructureResult{Structures: []compute.Structure{
		structure("EEE", "EUR", "2026-12-18", "-1", "1"),
		structure("JJJ", "JPY", "2026-12-18", "-1", "1"),
	}}, stk("EEE", 1, "100", "EUR"), stk("JJJ", 3, "10", "JPY")), "EEE", "JJJ")
	c.Fx = fxOf{rate: "150"}
	m, _ := build(t, c, "main")
	d := block(m, "delta")
	if d["gap"] == nil || d["gap"].(map[string]any)["reason"] == "" {
		t.Fatalf("a gap line must set the block gap: %v", d)
	}
	tot, ok := d["total"].(map[string]any)
	if !ok || tot["currency"] != "USD" || tot["text"] != "$0.60；计入 1 只，缺 1 只" {
		t.Fatalf("the converted yen total must stay beside the EUR gap: %v", d)
	}
}

func TestDeltaAllTotalsGapHasNoTotal(t *testing.T) {
	t.Parallel()
	c := okConfig(compute.StructureResult{Structures: []compute.Structure{
		structure("EEE", "EUR", "2026-12-18", "-1", "1")}}, stk("EEE", 1, "100", "EUR"))
	m, _ := build(t, c, "main")
	d := block(m, "delta")
	if d["total"] != nil || d["gap"] == nil {
		t.Fatalf("with no numeric total there is a gap and no total: %v", d)
	}
}

// dollarConfig is one stock AAA of 100 shares with a short put worth -30.5 shares, and AAA's print 90 as its spot.
func dollarConfig(stocks ...store.Position) risk_page.Config {
	var seen compute.StructureInput
	c := closeConfig(&seen, barsOf{})
	p, d := 90.0, time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	c.Eod = eodRows{{InstrumentID: 11, SessionDay: types.SerializableDate{Time: d}, UnderlyingPrice: &p}}
	res := compute.StructureResult{Structures: []compute.Structure{structure("AAA", "USD", "2026-12-18", "-30.5", "12.25")}}
	c.Structures = func() compute.OptionStructures { return structures{res: res} }
	if len(stocks) > 0 {
		c.Account = fakeAccount{rows: map[string][]store.Position{"2026-11-10": stocks}}
	}
	return c
}

type openNames []string

func (o openNames) Replay(compute.LedgerInput, compute.LedgerParams) compute.LedgerResult {
	var r compute.LedgerResult
	for _, n := range o {
		r.Positions = append(r.Positions, compute.LedgerPosition{Underlying: n, Status: "open"})
	}
	return r
}

// withSpot gives each named underlying the spot 10 through the stored print of its stock instrument.
func withSpot(c risk_page.Config, names ...string) risk_page.Config {
	p, d := 10.0, time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	rows := map[int64][]contracts.OptionEod{}
	var ids stockIDsOf
	for i, n := range names {
		id := int64(2080 + i)
		ids = append(ids, store.InstrumentName{InstrumentID: id, Type: "stock", Name: n})
		rows[id] = []contracts.OptionEod{{InstrumentID: int(11 + id), SessionDay: types.SerializableDate{Time: d}, UnderlyingPrice: &p}}
	}
	c.Ledgers = func() compute.OptionLedger { return openNames(names) }
	c.StockIDs, c.Eod, c.Terms, c.Bars = ids, eodByID{rows: rows}, termsOf{}, barsOf{}
	return c
}

func TestDeltaBlockDollar(t *testing.T) {
	t.Parallel()
	// covers: A3
	m, _ := build(t, dollarConfig(), "main")
	d := block(m, "delta")
	// 69.5 shares x 90 = 6255.00 dollars; 1% of it is 62.55
	rows := d["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows = %v", rows)
	}
	row := rows[0].(map[string]any)
	cell := row["delta"].(map[string]any)
	if cell["value"] != 6255.0 || cell["text"] != "$6,255.00；每 1% 约 $62.55" {
		t.Errorf("dollar cell = %v", cell)
	}
	if name := row["name"].(string); name != "AAA　股数 Delta +69.50" {
		t.Errorf("name keeps the share Delta: %q", name)
	}
	if tot := d["total"].(map[string]any); tot["value"] != 6255.0 || tot["text"] != "$6,255.00；计入 1 只，缺 0 只" {
		t.Errorf("total = %v", tot)
	}
	if d["title"] != "按标的的美元 Delta（等值股票市值）" {
		t.Errorf("title = %v", d["title"])
	}
	if mean := d["meaning"].(string); !strings.Contains(mean, "标的涨 1% 约赚/亏 美元 Delta 的 1%") {
		t.Errorf("meaning = %q", mean)
	}
	if d["gap"] != nil {
		t.Errorf("gap = %v", d["gap"])
	}
}

func TestDeltaRowsWithMissingSpot(t *testing.T) {
	t.Parallel()
	// covers: A1
	c := dollarConfig(stk("AAA", 1, "100", "USD"), stk("ZZZ", 9, "5", "USD"))
	m, _ := build(t, c, "main")
	d := block(m, "delta")
	if rows := d["rows"].([]any); len(rows) != 1 {
		t.Fatalf("rows = %v", rows)
	}
	if d["gap"] != nil {
		t.Errorf("a missing spot is not a block gap: %v", d["gap"])
	}
	if mean := d["meaning"].(string); !strings.Contains(mean, "缺 1 只：ZZZ（缺现价）") {
		t.Errorf("meaning = %q", mean)
	}
	if tot := d["total"].(map[string]any); tot["value"] != 6255.0 {
		t.Errorf("total = %v", tot)
	}
}
