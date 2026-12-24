package option_candidates_page

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// blockTierer is the judge of these tests: it answers one fixed Result, Blocks included.
type blockTierer struct{ res optiontierapi.Result }

func (b blockTierer) Judge(optiontierapi.Input) (optiontierapi.Result, error) { return b.res, nil }

var bandParams = optiontierapi.Params{
	DeltaMax: "0.3", ThinDelta: "0.15", MaxCashAgeDays: 3, DaysInYear: 365,
	BandOTMMinPct: "5", BandOTMMaxPct: "15", BandDeltaMin: "0.15", PerCompany: 3,
}

// blockPut is a stored put of underlying id with its spot and buy price.
func blockPut(n, id int, strike, spot string, buy *string) store.Candidate {
	c := tierPut(n, "ok", strike, "0.50")
	c.UnderlyingID, c.Spot, c.BuyPrice = id, new(spot), buy
	return c
}

// blockScenario is four companies: AAA sellable with a fold, BBB above its buy price with mixed rows, CCC with
// rows out of the band, DDD with no buy price and a valuation figure. res holds the blocks.
func blockScenario() (Config, optiontierapi.Result) { return blockScenarioWith(nil) }

// blockScenarioWith is blockScenario after edit, when set, has changed the stored rows and the verdicts.
func blockScenarioWith(edit func([]store.Candidate, []optiontierapi.Verdict)) (Config, optiontierapi.Result) {
	rows := []store.Candidate{
		blockPut(1, 7, "85.00", "96.50", new("90.00")), blockPut(2, 7, "88.00", "96.50", new("90.00")),
		blockPut(3, 7, "90.00", "96.50", new("90.00")), blockPut(4, 7, "100.00", "96.50", new("90.00")),
		blockPut(5, 7, "95.00", "96.50", new("90.00")),
		blockPut(6, 8, "135.00", "130.00", new("40.00")), blockPut(7, 8, "120.00", "130.00", new("40.00")),
		blockPut(8, 8, "125.00", "130.00", new("40.00")),
		blockPut(9, 9, "48.00", "50.00", new("45.00")), blockPut(10, 9, "44.00", "50.00", new("45.00")),
		blockPut(11, 10, "40.00", "41.20", nil), blockPut(12, 10, "39.00", "41.20", nil),
	}
	// The stored strategy marks of the rows the blocks fold for the band.
	for i, reason := range map[int]string{2: "over_cap:3", 8: "otm_low:4.0:5-15", 9: "delta_out:0.45:0.15-0.3"} {
		rows[i].Marks = `["not_in_strategy","` + reason + `"]`
	}
	k := func(i int) string { return keyOf(rows, i) }
	vs := []optiontierapi.Verdict{
		fitsVerdict(k(0)), checkVerdict(k(1), "no_open_interest"), fitsVerdict(k(2)),
		greyVerdict(k(3), "in_the_money"), aboveBuyVerdict(k(4)),
		greyVerdict(k(5), "in_the_money"), aboveBuyVerdict(k(6)), aboveBuyVerdict(k(7)),
		fitsVerdict(k(8)), checkVerdict(k(9), "delta_above_bound"),
		greyVerdict(k(10), "no_buy_price"), greyVerdict(k(11), "no_buy_price"),
	}
	if edit != nil {
		edit(rows, vs)
	}
	res := resultOf(vs...)
	res.Params = bandParams
	res.Companies = []optiontierapi.CompanyCount{
		{Company: "7", Fits: 3, Check: 1, Grey: 1}, {Company: "8", Fits: 2, Grey: 1},
		{Company: "9", Fits: 1, Check: 1}, {Company: "10", Grey: 2},
	}
	res.Blocks = []optiontierapi.CompanyBlock{
		{Company: "7", State: optiontierapi.StateSellable, Best: "87.5000", NFit: 3, NCheck: 1, NOpen: 1,
			Shown: []string{k(0), k(1), k(4)}, Folded: []string{k(3), k(2)},
			Why: []optiontierapi.GreyCount{{Code: "in_the_money", N: 1}, {Code: optiontierapi.FoldOverCap, N: 1}}},
		{Company: "9", State: optiontierapi.StateOutBand, NOpen: 2, Folded: []string{k(8), k(9)},
			Why: []optiontierapi.GreyCount{{Code: optiontierapi.FoldOTMLow, N: 1}, {Code: optiontierapi.FoldDeltaOut, N: 1}}},
		{Company: "8", State: optiontierapi.StateSellable, Best: "85.0000", NFit: 2, NOpen: 1,
			Shown: []string{k(6), k(7)}, Folded: []string{k(5)},
			Why: []optiontierapi.GreyCount{{Code: "in_the_money", N: 1}}},
		{Company: "10", State: optiontierapi.StateNoBuyPrice, Folded: []string{k(10), k(11)},
			Why: []optiontierapi.GreyCount{{Code: "no_buy_price", N: 2}}},
	}
	overviewOrdersOf(res.Blocks, k)
	c := tierConfig(rows, blockTierer{res: res})
	c.Names = &namesFake{names: map[int]string{7: "AAA", 8: "BBB", 9: "CCC", 10: "DDD"}}
	c.Valuation, c.Buy = &fakeValuation{st: valueState(valueEntry("DDD", valueReview()))}, &fakeBuy{price: "45"}
	c.ScanProgress = func(context.Context) []ScanProgressRead {
		return []ScanProgressRead{{Market: "us", Planned: 200, Captured: 150, Running: true}, {Market: "jp", Planned: 40, Captured: 37, Usable: 36}}
	}
	return c, res
}

// overviewOrdersOf sets the overview fields of the four blocks of blockScenario, k giving the key of a row: the
// shown and over-cap rows are in range, the rest out.
func overviewOrdersOf(blocks []optiontierapi.CompanyBlock, k func(int) string) {
	ids := func(at ...int) []string {
		out := []string{}
		for _, i := range at {
			out = append(out, k(i))
		}
		return out
	}
	set := func(b *optiontierapi.CompanyBlock, in, out []string, best, vsBuy string) {
		all := append(append([]string{}, in...), out...)
		b.InRange, b.OutRange, b.ByMargin, b.ByBelowSpot = in, out, all, all
		b.BestInRange, b.SpotVsBuyPct = best, vsBuy
	}
	set(&blocks[0], ids(0, 1, 4, 2), ids(3), "87.5000", "7.2222")
	set(&blocks[1], ids(), ids(8, 9), "", "11.1111")
	set(&blocks[2], ids(6, 7), ids(5), "85.0000", "225.0000")
	set(&blocks[3], ids(), ids(10, 11), "", "")
}

func scenarioView(t *testing.T) *tiersView {
	t.Helper()
	c, _ := blockScenario()
	return buildTiersOf(t, c)
}

func rowByID(v *tiersView, id string) (tierRow, bool) {
	for _, tv := range v.Tiers {
		for _, r := range tv.Rows {
			if r.ID == id {
				return r, true
			}
		}
	}
	return tierRow{}, false
}

func TestVerdictWordsAndTexts(t *testing.T) {
	t.Parallel()
	cv := companyView{Spot: "$130.00", BuyPrice: new("$40.00")}
	cb := optiontierapi.CompanyBlock{NFit: 2, NCheck: 1, NOpen: 4}
	want := []struct{ state, word, glyph, tone string }{
		{"sellable", "有可卖", "✓", "success"}, {"out_band", "筛选范围内暂无可卖", "!", "warn"},
		{"no_buy_price", "未设买入价·未判定", "–", "muted"},
		{"no_quote", "无报价", "–", "muted"}, {"blocked", "暂无可卖", "–", "muted"},
	}
	for _, w := range want {
		cb.State = w.state
		b := blockViewOf(cb, cv, bandParams)
		if b.Verdict != (verdictView{ID: w.state, Word: w.word, Glyph: w.glyph, Tone: w.tone}) {
			t.Errorf("%s verdict = %+v", w.state, b.Verdict)
		}
		if got := strings.Contains(b.Verdict.Word, "未判定"); got != (w.state == "no_buy_price") {
			t.Errorf("%s word %q: contains 未判定 = %v", w.state, b.Verdict.Word, got)
		}
		if n := len([]rune(b.VerdictText)); n == 0 || n > 200 {
			t.Errorf("%s text has %d characters", w.state, n)
		}
	}
	cb.State = "sellable"
	if got, wantText := blockViewOf(cb, cv, bandParams).VerdictText, "筛选范围内，按年化从高到低，最多 3 个：适合 2 个，待查 1 个；其余在下面折叠。"; got != wantText {
		t.Errorf("sellable text = %q", got)
	}
	cb.State = "out_band"
	if got, wantText := blockViewOf(cb, cv, bandParams).VerdictText, "有 4 个合约能卖，但都不在筛选范围内（价外 5% 到 15%，Delta 0.15 到 0.30，持仓量够），切到“全部”看每个合约的原因。"; got != wantText {
		t.Errorf("out_band text = %q", got)
	}
}

func TestFoldedSummaryCounts(t *testing.T) {
	t.Parallel()
	var keys []string
	for i := range 69 {
		keys = append(keys, "r"+strconv.Itoa(i))
	}
	cb := optiontierapi.CompanyBlock{Company: "7", State: "sellable", Folded: keys, Why: []optiontierapi.GreyCount{
		{Code: "in_the_money", N: 16}, {Code: "otm_low", N: 8}, {Code: "over_cap", N: 5}}}
	f := blockViewOf(cb, companyView{}, bandParams).Folded
	if f == nil || f.Title != "未显示 69" || f.Summary != "价内 16 · 价外不足 5% 8 · 超出每家 3 个 5" {
		t.Fatalf("folded = %+v", f)
	}
	if len(f.Reasons) != 3 || f.Reasons[1] != (foldReasonView{Code: "otm_low", Label: "价外不足 5%", Count: "8"}) {
		t.Errorf("reasons = %+v", f.Reasons)
	}
}

func TestShownPlusFoldedIsAllRows(t *testing.T) {
	t.Parallel()
	v := scenarioView(t)
	if v.ByCompany == nil {
		t.Fatal("no by_company")
	}
	byCompany := map[string]map[string]int{}
	keyOf := map[string]string{} // the v2 row has no company: its contract name is the ticker of its company
	for _, c := range v.Companies {
		keyOf[c.Ticker] = c.Key
	}
	for _, tv := range v.Tiers {
		for _, r := range tv.Rows {
			k := keyOf[r.Contract.Name]
			if byCompany[k] == nil {
				byCompany[k] = map[string]int{}
			}
			byCompany[k][r.ID]++
		}
	}
	for _, b := range v.ByCompany.Blocks {
		got := map[string]int{}
		for _, id := range b.RowIDs {
			got[id]++
		}
		if b.Folded != nil {
			sum := 0
			for _, r := range b.Folded.Reasons {
				n, err := strconv.Atoi(r.Count)
				if err != nil {
					t.Fatal(err)
				}
				sum += n
			}
			if sum != len(b.Folded.RowIDs) {
				t.Errorf("%s: reasons add to %d, folded ids %d", b.Company, sum, len(b.Folded.RowIDs))
			}
			for _, id := range b.Folded.RowIDs {
				got[id]++
			}
		}
		if !reflect.DeepEqual(got, byCompany[b.Company]) {
			t.Errorf("%s: shown and folded ids %v, rows %v", b.Company, got, byCompany[b.Company])
		}
	}
}

func TestBlocksOnlyForListedCompanies(t *testing.T) {
	t.Parallel()
	c, res := blockScenario()
	c.Valuation, c.Buy = nil, nil // DDD has no buy price and no figure: it is in the idle line
	v := buildTiersOf(t, c)
	if v.IdleNote == nil || !strings.Contains(*v.IdleNote, "DDD") {
		t.Fatalf("idle note = %v", v.IdleNote)
	}
	var got []string
	for _, b := range v.ByCompany.Blocks {
		got = append(got, b.Company)
	}
	if want := []string{"7", "9", "8"}; !reflect.DeepEqual(got, want) {
		t.Errorf("blocks = %v, want %v (the order of Blocks, no idle company)", got, want)
	}
	if len(res.Blocks) != 4 {
		t.Fatal("scenario changed")
	}
}

func TestRowTierBadge(t *testing.T) {
	t.Parallel()
	v := scenarioView(t)
	b := v.ByCompany.Blocks[0]
	fit, _ := rowByID(v, b.RowIDs[0])
	check, _ := rowByID(v, b.RowIDs[1])
	if fit.Tier == nil || *fit.Tier != (tierBadge{ID: "fits", Word: "适合", Glyph: "✓"}) {
		t.Errorf("fits row tier = %+v", fit.Tier)
	}
	if check.Tier == nil || *check.Tier != (tierBadge{ID: "check", Word: "待查", Glyph: "!"}) {
		t.Errorf("check row tier = %+v", check.Tier)
	}
	for _, bl := range v.ByCompany.Blocks {
		if bl.Folded == nil {
			continue
		}
		for _, id := range bl.Folded.RowIDs {
			if r, ok := rowByID(v, id); !ok || r.Tier != nil {
				t.Errorf("folded row %s: found %v, tier %+v", id, ok, r.Tier)
			}
		}
	}
}

func TestByCompanyAbsentWithoutBlocks(t *testing.T) {
	t.Parallel()
	c, res := blockScenario()
	res.Blocks = nil
	c.Tiers = blockTierer{res: res}
	v := buildTiersOf(t, c)
	if v.ByCompany != nil {
		t.Errorf("by_company = %+v", v.ByCompany)
	}
	for _, tv := range v.Tiers {
		for _, r := range tv.Rows {
			if r.Tier != nil {
				t.Errorf("row %s has a tier", r.ID)
			}
		}
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("by_company")) {
		t.Error("by_company in the payload")
	}
}

func TestJapaneseViewHasBlocks(t *testing.T) {
	t.Parallel()
	c, _ := jpConfig(t, 0, 1)
	probe := markTierer()
	c.Tiers = &fakeTierer{fn: func(in optiontierapi.Input) optiontierapi.Result {
		res := probe.fn(in)
		res.Params = bandParams
		keys := make([]string, len(in.Rows))
		for i, r := range in.Rows {
			keys[i] = r.Key
		}
		res.Blocks = []optiontierapi.CompanyBlock{{Company: "21", State: "sellable", NCheck: len(keys), Shown: keys}}
		return res
	}}
	p, _ := buildJP(t, c)
	if p.TiersJPY == nil || p.TiersJPY.ByCompany == nil || len(p.TiersJPY.ByCompany.Blocks) != 1 {
		t.Fatalf("yen view = %+v", p.TiersJPY)
	}
	if p.Tiers != nil && p.Tiers.ByCompany != nil {
		t.Error("the dollar view has the yen blocks")
	}
	if b := p.TiersJPY.ByCompany.Blocks[0]; len(b.RowIDs) != 2 || b.Folded != nil {
		t.Errorf("block = %+v", b)
	}
}

func TestLegendYieldBasis(t *testing.T) {
	t.Parallel()
	v := scenarioView(t)
	var text string
	for _, l := range v.ByCompany.Legend {
		if l.Tier == "yield" {
			text = l.Text
		}
	}
	for _, part := range []string{"到期天数", "占用的现金（行权价）", "日元公司在日本标签页，不和美元公司排在一起"} {
		if !strings.Contains(text, part) {
			t.Errorf("yield item %q lacks %q", text, part)
		}
	}
	var tiers []string
	for _, l := range v.ByCompany.Legend {
		tiers = append(tiers, l.Tier)
	}
	if want := []string{"fits", "check", "folded", "yield", "cash"}; !reflect.DeepEqual(tiers, want) {
		t.Errorf("legend = %v", tiers)
	}
}

func TestHeadingNote(t *testing.T) {
	t.Parallel()
	v := scenarioView(t)
	if v.ByCompany.HeadingNote != zhHeadingNote || v.ByCompany.HeadingNote == "" {
		t.Errorf("heading note = %q", v.ByCompany.HeadingNote)
	}
	if v.Heads == nil || v.Heads.Tiers != "合约分档" || v.Heads.CompaniesNote != "每家公司两行：上行看价格，下行看估值和合约数量" {
		t.Errorf("heads = %+v", v.Heads)
	}
	for _, c := range v.ByCompany.Columns {
		if c.ID == "premium" && (c.Label != "权利金 / 年化" || deref(c.Hint) != "每份合约的权利金；下一行是年化收益，也是每家公司内排序的依据。") {
			t.Errorf("premium column = %+v", c)
		}
	}
}

func TestByCompanyGolden(t *testing.T) {
	t.Parallel()
	c, _ := blockScenario()
	raw, err := Build(context.Background(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	var page map[string]json.RawMessage
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if err := pageSchema(t).Validate(doc); err != nil {
		t.Fatalf("the page breaks its schema: %v", err)
	}
	var tiers struct {
		ByCompany json.RawMessage `json:"by_company"`
	}
	if err := json.Unmarshal(page["short_put_tiers"], &tiers); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/by_company.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := jsonschema.UnmarshalJSON(bytes.NewReader(want)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(compact(t, want), compact(t, tiers.ByCompany)) {
		t.Errorf("by_company differs from testdata/by_company.golden.json:\n%s", tiers.ByCompany)
	}
}

func aboveBuyVerdict(key string) optiontierapi.Verdict {
	v := fitsVerdict(key)
	v.Notes = []string{"above_buy_price"}
	return v
}

// TestContractsFixtureV2: contracts/fixtures/page.option_candidates_page.v2.ok.json (checked against the v2 schema
// by the contracts table test) is the page Build writes for blockScenario, indented by two spaces. After an
// intended change, rewrite it from this page.
func TestContractsFixtureV2(t *testing.T) {
	t.Parallel()
	c, _ := blockScenario()
	raw, err := Build(context.Background(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../../contracts/fixtures/page.option_candidates_page.v2.ok.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(compact(t, want), compact(t, raw)) {
		t.Error("the v2 contracts fixture is not the page Build writes for blockScenario")
	}
}

func TestBlockStockURL(t *testing.T) {
	t.Parallel()
	c, _ := blockScenario()
	v := buildTiersOf(t, c)
	tickers := map[string]string{}
	for _, cv := range v.Companies {
		tickers[cv.Key] = cv.Ticker
	}
	for _, b := range v.ByCompany.Blocks {
		if want := "/options/stock/" + tickers[b.Company]; b.StockURL != want {
			t.Errorf("block %s: stock_url %q, want %q", b.Company, b.StockURL, want)
		}
	}
}

func TestStockURLOf(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, ticker, want string }{
		{"plain", "AAPL", "/options/stock/AAPL"},
		{"dash and underscore", "BRK-B_1", "/options/stock/BRK-B_1"},
		{"empty", "", ""},
		{"dot", "BRK.B", ""},
		{"space", "A B", ""},
		{"slash", "a/b", ""},
		{"non ascii", "苹果", ""},
		{"too long", strings.Repeat("x", 65), ""},
		{"longest", strings.Repeat("x", 64), "/options/stock/" + strings.Repeat("x", 64)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := stockURLOf(tt.ticker); got != tt.want {
				t.Errorf("stockURLOf(%q) = %q, want %q", tt.ticker, got, tt.want)
			}
		})
	}
}

func TestBlockWithoutKeyHasNoStockURL(t *testing.T) {
	t.Parallel()
	b := blockViewOf(optiontierapi.CompanyBlock{Company: "7", State: optiontierapi.StateBlocked}, companyView{Key: "7", Ticker: "BRK.B"}, optiontierapi.Params{})
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "stock_url") {
		t.Errorf("block without a usable key carries stock_url: %s", raw)
	}
}
