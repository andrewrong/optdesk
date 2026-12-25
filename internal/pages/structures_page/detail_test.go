package structures_page_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/atombender/go-jsonschema/pkg/types"
	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/pages/structures_page"
	"github.com/andrewrong/optdesk/internal/store"
)

const testDay = contracts.Day("2026-11-09")

var testAt = time.Date(2026, 11, 9, 1, 0, 0, 0, time.UTC)

type (
	stubLedger   struct{ store.OptionLedgerReader }
	stubSessions struct{ store.SessionDayReader }
	stubAccount  struct{ store.AccountReader }
	stubEod      struct{ store.OptionEodReader }
	stubTerms    struct{ store.OptionTermsReader }
)

func (stubLedger) FlexTradeRows(context.Context, string) ([]store.FlexTradeRow, error) {
	return nil, nil
}

func (stubSessions) SessionDays(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SessionDay, error) {
	var out []contracts.SessionDay
	for _, d := range []string{"2026-11-05", "2026-11-06", "2026-11-09"} {
		t, _ := time.Parse("2006-01-02", d)
		out = append(out, contracts.SessionDay{CalendarID: "XNYS", IsSession: true, SessionDay: types.SerializableDate{Time: t}})
	}
	return out, nil
}

// stubAccount holds one stock row of MSFT (instrument 88) in the capture of 2026-11-06.
func (stubAccount) Positions(_ context.Context, _, day string) ([]store.Position, error) {
	if day == "2026-11-06" {
		return []store.Position{{SecType: "stock", Symbol: "MSFT", ConID: 88}}, nil
	}
	return nil, nil
}

// stubEod holds the quotes of the two put contracts of MSFT on 2026-11-06.
func (stubEod) OptionEod(context.Context, int64, contracts.Day, contracts.Day) ([]contracts.OptionEod, error) {
	day := types.SerializableDate{Time: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)}
	row := func(id int, bid, ask, delta, gamma, theta, vega float64) contracts.OptionEod {
		u := 320.0
		return contracts.OptionEod{InstrumentID: id, SessionDay: day, Bid: &bid, Ask: &ask, UnderlyingPrice: &u,
			Delta: &delta, Gamma: &gamma, ThetaPerCalendarDay: &theta, VegaPerVolPoint: &vega}
	}
	return []contracts.OptionEod{row(1, 1.0, 1.2, -0.125, 0.01, 0.02, 0.03), row(2, 1.1, 1.3, -0.25, 0.02, 0.04, 0.06)}, nil
}

func (stubTerms) OptionTerms(context.Context, []int64) ([]store.OptionTerms, error) {
	return []store.OptionTerms{
		{InstrumentID: 1, Right: "P", Strike: "300", ExpirationDate: "2026-12-18"},
		{InstrumentID: 2, Right: "P", Strike: "310", ExpirationDate: "2026-12-18"},
	}, nil
}

type replayStub struct{ res compute.LedgerResult }

func (r replayStub) Replay(compute.LedgerInput, compute.LedgerParams) compute.LedgerResult {
	return r.res
}

type ruleStub struct{ res compute.StructureResult }

func (r ruleStub) Evaluate(compute.StructureInput, compute.StructureParams) compute.StructureResult {
	return r.res
}

// fixture is the testdata of a page: what Evaluate returns and the pieces Replay returns.
type fixture struct {
	Result    compute.StructureResult
	Positions []compute.LedgerPosition
}

func readFixture(t *testing.T, name string) fixture {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var fx fixture
	if err := json.Unmarshal(b, &fx); err != nil {
		t.Fatal(err)
	}
	return fx
}

// config wires the fixture; quotes false leaves the quote readers out.
func (fx fixture) config(quotes bool) structures_page.Config {
	c := structures_page.Config{
		RunID: "run1", BuildID: "build1", Zone: time.FixedZone("CST", 8*3600), Aliases: []string{"main"},
		Ledger: stubLedger{}, Sessions: stubSessions{}, Account: stubAccount{},
		Ledgers:    func() compute.OptionLedger { return replayStub{res: compute.LedgerResult{Positions: fx.Positions}} },
		Structures: func() compute.OptionStructures { return ruleStub{res: fx.Result} },
	}
	if quotes {
		c.Eod, c.Terms = stubEod{}, stubTerms{}
		c.StockIDs = stubIDs{}
		c.CurrentPrice = func(context.Context, string) (shared.CurrentPrice, bool, error) {
			return shared.CurrentPrice{Price: "320", At: time.Date(2026, 11, 10, 6, 0, 0, 0, time.UTC)}, true, nil
		}
	}
	return c
}

func buildWith(t *testing.T, c structures_page.Config, id string) map[string]any {
	t.Helper()
	b, err := structures_page.NewDetailPage(c, "main", id).Build(context.Background(), nil, testDay, testAt)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func (fx fixture) build(t *testing.T, id string, quotes bool) map[string]any {
	t.Helper()
	return buildWith(t, fx.config(quotes), id)
}

func obj(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("%v is not an object", v)
	}
	return m
}

func list(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("%v is not a list", v)
	}
	return l
}

const (
	spreadID = "main:T101:1"
	gapsID   = "main:T200:1"
)

func TestFindByID(t *testing.T) {
	t.Parallel()
	fx := readFixture(t, "detail_spread")
	other := fx.Result.Structures[0]
	other.ID, other.Underlying = "main:T999:1", "ZZZ"
	fx.Result.Other = []compute.Structure{other}
	for id, want := range map[string]string{spreadID: "MSFT put 价差", "main:T999:1": "ZZZ put 价差"} {
		m := fx.build(t, id, true)
		if m["title"] != want || m["scope"] != "main" || m["schema"] != "structure_detail" || m["schema_version"] != 3.0 {
			t.Errorf("%s: title = %v, scope = %v", id, m["title"], m["scope"])
		}
	}
}

func TestIDNotOpenIsGapPage(t *testing.T) {
	t.Parallel()
	m := readFixture(t, "detail_spread").build(t, "main:T000:9", true)
	if m["sentence"] != "该结构已不在持仓中" || m["run_status"] != "partial" {
		t.Fatalf("sentence = %v, status = %v", m["sentence"], m["run_status"])
	}
	for _, k := range []string{"payoff", "greeks"} {
		if g := obj(t, m[k]); g["text"] != "该结构已不在持仓中" {
			t.Errorf("%s = %v", k, g)
		}
	}
	if len(list(t, m["legs"])) != 1 || len(list(t, m["fills"])) != 0 || len(list(t, m["timeline"])) != 0 {
		t.Errorf("page = %v", m)
	}
	validate(t, "gap page", m)
}

func TestTilesFromFigures(t *testing.T) {
	t.Parallel()
	m := readFixture(t, "detail_spread").build(t, spreadID, true)
	tl := obj(t, m["tiles"])
	for key, want := range map[string]string{"pnl": "$140.00", "max_gain": "$150.00", "max_loss": "−$850.00", "break_even": "$308.50"} {
		fig := obj(t, obj(t, tl[key])["figure"])
		if fig["text"] != want || fig["unit"] != "usd" {
			t.Errorf("%s = %v, want %s", key, fig, want)
		}
	}
	if fig := obj(t, obj(t, tl["max_loss"])["figure"]); fig["value"] != -850.0 {
		t.Errorf("max_loss value = %v", fig["value"])
	}
	// a gap figure stays a named gap, and a naked call's max loss reads as unbounded
	g := readFixture(t, "detail_gaps").build(t, gapsID, true)
	gt := obj(t, g["tiles"])
	if r := obj(t, obj(t, gt["pnl"])["figure"])["reason"]; r != "missing_quote" {
		t.Errorf("pnl gap = %v", r)
	}
	if loss := obj(t, obj(t, gt["max_loss"])["figure"]); loss["reason"] != "no_rule" || loss["text"] != "无上限" {
		t.Errorf("max_loss = %v", loss)
	}
}

func TestLevelsDistance(t *testing.T) {
	t.Parallel()
	m := readFixture(t, "detail_spread").build(t, spreadID, true)
	var got []string
	for _, l := range list(t, m["key_levels"]) {
		lv := obj(t, l)
		got = append(got, lv["name"].(string)+"="+obj(t, lv["price"])["text"].(string)+" "+lv["distance"].(string))
	}
	want := []string{"买入腿行权价=300 -6.3%", "卖出腿行权价=310 -3.1%", "盈亏平衡价=308.5 -3.6%"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("levels = %v, want %v", got, want)
	}
	// without a cached price the distance is a gap, never a zero
	gc := readFixture(t, "detail_gaps").config(true)
	gc.CurrentPrice = nil
	g := buildWith(t, gc, gapsID)
	if d := obj(t, obj(t, list(t, g["key_levels"])[0])["distance"]); d["reason"] != "missing_quote" {
		t.Errorf("distance = %v", d)
	}
}

func schemaOf(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile("../../../contracts/schemas/page.structure_detail.v3.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("schema.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("schema.json")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validate(t *testing.T, name string, m map[string]any) {
	t.Helper()
	b, _ := json.Marshal(m)
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if err := schemaOf(t).Validate(v); err != nil {
		t.Errorf("%s: %v\n%s", name, err, b)
	}
}

func TestOutputValidatesAgainstSchema(t *testing.T) {
	t.Parallel()
	spread, gaps := readFixture(t, "detail_spread"), readFixture(t, "detail_gaps")
	validate(t, "spread", spread.build(t, spreadID, true))
	validate(t, "spread without quote readers", spread.build(t, spreadID, false))
	validate(t, "gaps", gaps.build(t, gapsID, true))
	validate(t, "gaps without quote readers", gaps.build(t, gapsID, false))
	// the spread page is complete: every block is a figure, not a gap
	m := spread.build(t, spreadID, true)
	if m["run_status"] != "ok" || len(list(t, m["gaps"])) != 0 {
		t.Errorf("run_status = %v, gaps = %v", m["run_status"], m["gaps"])
	}
}

func TestDetailKindGloss(t *testing.T) {
	t.Parallel()
	mk := func(kind string, qty ...string) compute.StructureResult {
		var legs []compute.StructureLeg
		for i, q := range qty {
			legs = append(legs, compute.StructureLeg{PositionID: "main:T1:" + string(rune('1'+i)), Right: "P", Strike: "300",
				Expiry: "2026-12-18", Quantity: q, Multiplier: "100"})
		}
		return compute.StructureResult{Structures: []compute.Structure{{ID: "main:T1:1", Alias: "main", Underlying: "MSFT",
			Currency: "USD", Kind: kind, Legs: legs}}}
	}
	spread := readFixtureless(mk("put_debit_spread", "1", "-1")).build(t, "main:T1:1", false)
	sub, _ := spread["subline"].(string)
	const head = "put 借方价差 · 到期 2026-12-18 · 账户 main · "
	if len(sub) <= len(head) || sub[:len(head)] != head {
		t.Fatalf("subline = %q, want the gloss after %q", sub, head)
	}
	if want := head + "买入较高行权价put、卖出较低行权价put，同一到期日"; sub != want {
		t.Fatalf("subline = %q, want %q", sub, want)
	}
	short := readFixtureless(mk("short_put", "-1")).build(t, "main:T1:1", false)
	if got := short["subline"]; got != "Short put"+" · 到期 2026-12-18 · 账户 main" {
		t.Fatalf("subline = %v, want no gloss", got)
	}
}

func readFixtureless(res compute.StructureResult) fixture { return fixture{Result: res} }

// stubIDs knows MSFT as the stock instrument 88.
type stubIDs struct{}

func (stubIDs) StockIDs(context.Context, []string) ([]store.InstrumentName, error) {
	return []store.InstrumentName{{InstrumentID: 88, Name: "MSFT"}}, nil
}

// oldEnglishTexts are the English sentences the structure pages used to print.
var oldEnglishTexts = []string{
	"No quote", "Stale quote", "Non-USD contract", "No such figure", "No data", "Missing input", "Reader not connected",
	"Valued at mid price", "At expiry", "Expiry price", "breakeven price", "this expiry price",
	"Strike of the", "Underlying price where", "Showing only", "Some fills", "No limit",
	"no longer held", "Cannot read",
}

// gatherTexts collects the sentences a page prints for a gap or a hint: the text of every gap, the caption of
// every tile and the note of every key level.
func gatherTexts(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		if _, isGap := x["reason"]; isGap {
			if s, ok := x["text"].(string); ok {
				*out = append(*out, s)
			}
		}
		for k, c := range x {
			if s, ok := c.(string); ok && (k == "caption" || k == "note") {
				*out = append(*out, s)
			}
			gatherTexts(c, out)
		}
	case []any:
		for _, c := range x {
			gatherTexts(c, out)
		}
	}
}

func TestStructureGapTextsAreChinese(t *testing.T) {
	t.Parallel()
	pages := map[string]map[string]any{
		"missing quote": readFixture(t, "detail_gaps").build(t, gapsID, true),
		"no reader":     readFixture(t, "detail_gaps").build(t, gapsID, false),
		"spread":        readFixture(t, "detail_spread").build(t, spreadID, true),
		"not open":      readFixture(t, "detail_spread").build(t, "main:T000:9", true),
	}
	fx := readFixture(t, "detail_gaps")
	fx.Result.Structures[0].Currency = "JPY"
	pages["foreign currency"] = fx.build(t, gapsID, true)
	for name, m := range pages {
		texts := []string{}
		gatherTexts(m, &texts)
		if len(texts) == 0 {
			t.Fatalf("%s: no gap text found", name)
		}
		for _, s := range texts {
			if !hasHan(s) {
				t.Errorf("%s: %q has no Chinese character", name, s)
			}
			for _, old := range oldEnglishTexts {
				if strings.Contains(s, old) {
					t.Errorf("%s: %q holds the old sentence %q", name, s, old)
				}
			}
		}
	}
	// the tiles and the key levels are among the texts checked
	m := pages["missing quote"]
	if c := obj(t, obj(t, m["tiles"])["pnl"])["caption"]; c != "按中间价估值" {
		t.Errorf("pnl caption = %v", c)
	}
	if n := obj(t, list(t, m["key_levels"])[0])["note"]; n != "合约的行权价" {
		t.Errorf("level note = %v", n)
	}
}

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestLevelsTitleUnchanged(t *testing.T) {
	t.Parallel()
	m := readFixture(t, "detail_spread").build(t, spreadID, true)
	if m["levels_title"] != "关键价位" {
		t.Fatalf("levels_title = %v", m["levels_title"])
	}
}

func TestDetailNoReaderSentenceIsChinese(t *testing.T) {
	t.Parallel()
	fx := readFixture(t, "detail_spread")
	c := fx.config(true)
	c.Ledger = nil
	m := buildWith(t, c, spreadID)
	if m["run_status"] != "failed" || m["sentence"] != "无法读取持仓结构" {
		t.Fatalf("status = %v, sentence = %v", m["run_status"], m["sentence"])
	}
}

func TestDetailUnmappedKindTitle(t *testing.T) {
	t.Parallel()
	res := compute.StructureResult{Structures: []compute.Structure{{ID: "main:T1:1", Alias: "main", Underlying: "MSFT",
		Currency: "USD", Kind: "butterfly", Legs: []compute.StructureLeg{{PositionID: "main:T1:1", Right: "P", Strike: "300",
			Expiry: "2026-12-18", Quantity: "1", Multiplier: "100"}}}}}
	m := readFixtureless(res).build(t, "main:T1:1", false)
	if got := m["title"]; got != "MSFT 未识别" {
		t.Fatalf("title = %v, want the Unidentified text", got)
	}
}

// heldRule gives its structures only while the ledger still holds a position.
type heldRule struct{ res compute.StructureResult }

func (r heldRule) Evaluate(in compute.StructureInput, _ compute.StructureParams) compute.StructureResult {
	if len(in.Positions) == 0 {
		return compute.StructureResult{}
	}
	return r.res
}

// covers: A7
func TestClosedLegsNotedOnDetail(t *testing.T) {
	t.Parallel()
	const want = "疑似已平仓 1 条，等对账单确认：MSFT P310 2026-12-18 (-1)"
	fx := readFixture(t, "detail_spread")
	for _, tc := range []struct {
		name string
		gone bool // every leg of the structure is suspected closed
	}{{"partly closed", false}, {"all closed", true}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := fx.config(true)
			c.Structures = func() compute.OptionStructures { return heldRule{res: fx.Result} }
			c.StillHeld = func(_ context.Context, _ string, _ contracts.Day,
				ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
				if tc.gone {
					ps = nil
				}
				return ps, []string{"MSFT P310 2026-12-18 (-1)", "ZZZ P1 2026-12-18 (-1)"}
			}
			m := buildWith(t, c, spreadID)
			sentence, _ := m["sentence"].(string)
			if !strings.HasPrefix(sentence, want) || strings.Contains(sentence, "ZZZ") {
				t.Fatalf("sentence = %q", sentence)
			}
			validate(t, tc.name, m)
		})
	}
}
