package option_candidates_page

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// The representative large page of R-optdesk-23 (the 11-30 candidates page: about 18.5 MB, 18.45 MB of it
// short_put_tiers). bigScenario builds the same shape from invented numbers: bigCompanies companies with
// bigPerCompany stored short puts each, by_company blocks (3 shown, the rest folded), and the evidence fields on
// every fit and check row. The visible-content extractor below lists everything the web page renders from
// short_put_tiers, in render order; testdata/big_visible.golden.txt is that list from the v1 builder before any
// shape change, and the later schema versions must reproduce it line by line.

const (
	bigCompanies  = 40
	bigPerCompany = 50
)

var updateBig = flag.Bool("update-big", false, "rewrite testdata/big_visible.golden.txt")

func bigScenario() Config { return bigScenarioOf(bigCompanies) }

// bigScenarioOf is bigScenario with n companies of bigPerCompany short puts each.
func bigScenarioOf(n int) Config {
	var rows []store.Candidate
	var vs []optiontierapi.Verdict
	var res optiontierapi.Result
	names := map[int]string{}
	shown := map[int][]string{}
	folded := map[int][]string{}
	counts := map[int]*optiontierapi.CompanyCount{}
	for c := range n {
		uid := 100 + c
		names[uid] = fmt.Sprintf("C%02d", c)
		counts[uid] = &optiontierapi.CompanyCount{Company: strconv.Itoa(uid)}
		for j := range bigPerCompany {
			n := c*bigPerCompany + j + 1
			strike := fmt.Sprintf("%d.00", 40+j)
			row := tierPut(n, "blocked", strike, fmt.Sprintf("0.%02d", 10+j))
			row.UnderlyingID, row.Spot, row.BuyPrice = uid, new("96.50"), new("90.00")
			row.Expiry = "2026-12-18"
			if j%2 == 1 {
				row.Expiry = "2027-01-15"
			}
			rows = append(rows, row)
			key := keyOf(rows, len(rows)-1)
			var v optiontierapi.Verdict
			switch j % 5 {
			case 0:
				v = fitsVerdict(key)
				counts[uid].Fits++
			case 1:
				v = checkVerdict(key, "no_open_interest")
				counts[uid].Check++
			case 2:
				v = greyVerdict(key, "in_the_money")
				counts[uid].Grey++
			case 3:
				v = greyVerdict(key, "no_buy_price")
				v.MarginPct, v.Why = "", map[string]string{"margin": "no_buy_price"}
				counts[uid].Grey++
			default:
				v = fitsVerdict(key)
				v.Notes = []string{"thin_premium"}
				counts[uid].Fits++
			}
			vs = append(vs, v)
			if (v.Tier == "fits" || v.Tier == "check") && len(shown[uid]) < 3 {
				shown[uid] = append(shown[uid], key)
			} else {
				folded[uid] = append(folded[uid], key)
			}
		}
	}
	res = resultOf(vs...)
	res.Params = bandParams
	res.Companies = nil
	for c := range n {
		uid := 100 + c
		res.Companies = append(res.Companies, *counts[uid])
		res.Blocks = append(res.Blocks, optiontierapi.CompanyBlock{
			Company: strconv.Itoa(uid), State: optiontierapi.StateSellable, Best: "87.5000",
			NFit: len(shown[uid]), NOpen: counts[uid].Fits + counts[uid].Check - len(shown[uid]),
			Shown: shown[uid], Folded: folded[uid],
			// The overview lists every row of the company, in three orders.
			InRange: shown[uid], OutRange: folded[uid],
			ByMargin: slices.Concat(shown[uid], folded[uid]), ByBelowSpot: slices.Concat(shown[uid], folded[uid]),
			Why: []optiontierapi.GreyCount{{Code: "in_the_money", N: len(folded[uid])}},
		})
	}
	res.Common = []string{"earnings_unconfirmed"}
	res.Kept = []optiontierapi.Kept{{Code: "no_buy_price", N: n * bigPerCompany / 5}}
	cf := tierConfig(rows, blockTierer{res: res})
	cf.Names = &namesFake{names: names}
	cf.Figures = &tierFigs{}
	cf.ATMFor = (&atmCalls{iv: "0.294", strike: "95.00"}).fn
	cf.Readings = allReadings("2026-11-09")
	cf.Account, cf.Aliases = &fakeAccount{values: cashAt("A", "2026-11-09", "120000.00")}, []string{"A"}
	return cf
}

func bigPage(t *testing.T) []byte {
	t.Helper()
	return buildBytes2(t, bigScenario())
}

// bigPageV1 is the page of bigScenario in the v1 shape, as the builder wrote it before v2.
func bigPageV1(t *testing.T) []byte {
	t.Helper()
	b, err := buildV1(t.Context(), bigScenario(), nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func buildBytes2(t *testing.T, c Config) []byte {
	t.Helper()
	b, err := Build(t.Context(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// ---- the visible-content extractor -------------------------------------------------------------------------

type vis struct {
	buf bytes.Buffer
}

func (v *vis) add(kind string, parts ...any) {
	v.buf.WriteString(kind)
	for _, p := range parts {
		v.buf.WriteString(" | ")
		v.buf.WriteString(txt(p))
	}
	v.buf.WriteByte('\n')
}

func txt(p any) string {
	switch x := p.(type) {
	case nil:
		return "∅"
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	}
	b, _ := json.Marshal(p)
	return string(b)
}

type obj = map[string]any

func get(o obj, k string) any { return o[k] }
func arr(o obj, k string) []any {
	a, _ := o[k].([]any)
	return a
}
func sub(o obj, k string) obj {
	m, _ := o[k].(obj)
	return m
}

func (v *vis) badges(kind string, items []any) {
	for _, it := range items {
		b := it.(obj)
		v.add(kind, get(b, "code"), get(b, "label"), get(b, "gloss"), get(b, "tone"))
	}
}

func (v *vis) pair(id string, p obj) {
	if g := sub(p, "gap"); g != nil {
		v.add("cell", id, "gap", get(g, "text"))
		return
	}
	v.add("cell", id, get(p, "main"), get(p, "sub"))
}

func (v *vis) company(c obj, labels obj, verdict obj) {
	v.add("company", get(c, "key"), get(c, "ticker"), get(c, "buy_price"), get(c, "price_note"), get(c, "spot_text"),
		get(c, "spot_note"), get(c, "earnings_text"))
	if b := sub(c, "source_badge"); b != nil {
		v.badges("company-source", []any{b})
	}
	if val := sub(c, "valuation"); val != nil {
		v.add("company-valuation", get(val, "line_label"), get(val, "line_text"), get(val, "note"), get(val, "run_state"))
	}
	if verdict == nil {
		if t := sub(c, "tier"); t != nil {
			v.add("company-tier", get(t, "id"), get(t, "glyph"), get(t, "word"))
		}
		if p := sub(c, "count_parts"); p != nil && labels != nil {
			v.add("company-counts", get(p, "fits"), get(p, "check"), get(p, "grey"))
		}
	}
}

func (v *vis) row(tier obj, r obj, fit bool) {
	mark := tier
	if own := sub(r, "tier"); own != nil {
		mark = own
	}
	if mark != nil {
		v.add("row", get(r, "id"), get(mark, "id"), get(mark, "word"))
	} else {
		v.add("row", get(r, "id"))
	}
	ct := sub(r, "contract")
	v.add("contract", get(ct, "name"), get(ct, "strike"), get(ct, "expiry"), get(ct, "dte"))
	for _, id := range []string{"margin", "below_spot", "premium"} {
		v.pair(id, sub(r, id))
	}
	v.badges("badge", arr(r, "badges"))
	v.badges("note", arr(r, "notes"))
	if tier != nil && tier["collapsed"] == true && sub(r, "tier") == nil {
		v.add("line", get(r, "line"))
		return
	}
	for _, it := range arr(r, "fields") {
		f := it.(obj)
		v.add("field", get(f, "id"), get(f, "label"), get(f, "hint"))
		if g := sub(f, "gap"); g != nil {
			v.add("field-gap", get(g, "text"))
		} else {
			v.add("field-value", get(f, "value"))
		}
		v.badges("field-badge", arr(f, "badges"))
	}
}

func (v *vis) columns(cols []any) {
	for _, it := range cols {
		c := it.(obj)
		v.add("column", get(c, "id"), get(c, "label"), get(c, "hint"))
	}
}

func (v *vis) legend(items []any) {
	for _, it := range items {
		l := it.(obj)
		v.add("legend", get(l, "tier"), get(l, "title"), get(l, "text"))
	}
}

// blocks lists the company blocks of the by_company layout: strip, shown rows, folded lines.
func (v *vis) blocks(by obj, companies, rows map[string]obj, labels obj) {
	v.columns(arr(by, "columns"))
	for _, it := range arr(by, "blocks") {
		b := it.(obj)
		c := companies[get(b, "company").(string)]
		if c == nil {
			continue
		}
		vd := sub(b, "verdict")
		v.add("block", get(b, "company"), get(vd, "id"), get(vd, "glyph"), get(vd, "word"), get(vd, "tone"),
			get(b, "best_yield"), get(b, "verdict_text"))
		v.company(c, labels, vd)
		for _, id := range arr(b, "row_ids") {
			if r := rows[id.(string)]; r != nil {
				v.row(nil, r, true)
			}
		}
		f := sub(b, "folded")
		if f == nil {
			continue
		}
		v.add("folded", get(f, "title"), get(f, "summary"))
		for _, id := range arr(f, "row_ids") {
			if r := rows[id.(string)]; r != nil {
				v.add("folded-line", get(r, "id"), get(r, "line"))
			}
		}
	}
}

// tiers lists the tier sections of the layout without by_company.
func (v *vis) tiers(tv obj, rows map[string]obj) {
	if h := sub(tv, "heads"); h != nil {
		v.add("heads_tiers", get(h, "tiers"))
	}
	v.columns(arr(tv, "columns"))
	for _, it := range arr(tv, "tiers") {
		t := it.(obj)
		v.add("tier", get(t, "id"), get(t, "word"), get(t, "icon"), get(t, "title"), get(t, "explain"), get(t, "collapsed"))
		cos := arr(t, "companies")
		if len(cos) == 0 {
			for _, r := range arr(t, "rows") {
				v.row(t, r.(obj), false)
			}
			continue
		}
		for _, c := range cos {
			co := c.(obj)
			v.add("tier-company", get(co, "company"), get(co, "count"))
			for _, id := range arr(co, "row_ids") {
				v.row(t, rows[id.(string)], false)
			}
		}
	}
}

// visibleOf lists the content the web page shows for short_put_tiers (a decoded object), in render order.
func visibleOf(tv obj) string {
	v := &vis{}
	v.add("buy_hint", get(tv, "buy_hint"))
	for _, it := range arr(tv, "common") {
		m := it.(obj)
		v.add("common", get(m, "code"), get(m, "label"), get(m, "gloss"))
	}
	v.add("kept", get(tv, "kept"), get(tv, "kept_note"))
	by := sub(tv, "by_company")
	if by != nil {
		v.legend(arr(by, "legend"))
	} else {
		v.legend(arr(tv, "legend"))
	}
	if h := sub(tv, "heads"); h != nil {
		if by != nil {
			v.add("heads", get(h, "companies"), get(by, "heading_note"))
		} else {
			v.add("heads", get(h, "companies"), get(h, "companies_note"))
		}
	}
	labels := sub(tv, "strip_labels")
	if labels != nil {
		v.add("strip_labels", get(labels, "spot"), get(labels, "buy_price"), get(labels, "next_earnings"), get(labels, "contracts"),
			get(labels, "fits"), get(labels, "check"), get(labels, "grey"), get(labels, "grey_hint"))
	}
	rows := map[string]obj{}
	for _, it := range arr(tv, "tiers") {
		for _, r := range arr(it.(obj), "rows") {
			rows[get(r.(obj), "id").(string)] = r.(obj)
		}
	}
	companies := map[string]obj{}
	for _, it := range arr(tv, "companies") {
		companies[get(it.(obj), "key").(string)] = it.(obj)
	}
	if by != nil {
		v.blocks(by, companies, rows, labels)
	} else {
		for _, it := range arr(tv, "companies") {
			v.company(it.(obj), labels, nil)
		}
	}
	v.add("card_note", get(tv, "card_note"))
	if by == nil {
		v.tiers(tv, rows)
	}
	v.add("idle_note", get(tv, "idle_note"))
	v.add("stored_title", get(tv, "stored_title"))
	return v.buf.String()
}

// tierKeys are the page keys of the two tier views.
var tierKeys = []string{"short_put_tiers", "short_put_tiers_jpy"}

func decodePage(t *testing.T, page []byte) obj {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(page))
	dec.UseNumber()
	var top obj
	if err := dec.Decode(&top); err != nil {
		t.Fatal(err)
	}
	return top
}

// tiersVisible is visibleOf of a decoded tier view of either shape: a v2 view (it has badge_defs) is first read
// back to the v1 shape in place.
func tiersVisible(tv obj) string {
	if _, v2 := tv["badge_defs"]; v2 {
		expandTiersV2(tv)
	}
	return visibleOf(tv)
}

// restDigest is the digest of the page without the given keys, at schema_version 1 (the golden is of the v1 page;
// the version number is the one other difference of v2).
func restDigest(top obj, drop ...string) string {
	for _, k := range drop {
		delete(top, k)
	}
	top["schema_version"] = json.Number("1")
	rest, _ := json.Marshal(top) // map keys are sorted
	sum := sha256.Sum256(rest)
	return "rest-of-page sha256/u32 | " + strconv.FormatUint(uint64(binary.BigEndian.Uint32(sum[:4])), 10) + "\n"
}

// pageVisible is visibleOf of the short_put_tiers of a page (v1 or v2), followed by the digest of the rest of the
// page (everything but the short_put_tiers key), which a change of the tiers must not touch.
func pageVisible(t *testing.T, page []byte) string {
	t.Helper()
	top := decodePage(t, page)
	tv, _ := top["short_put_tiers"].(obj)
	if tv == nil {
		t.Fatal("no short_put_tiers")
	}
	return tiersVisible(tv) + restDigest(top, "short_put_tiers")
}

// allVisible is what the web shows of both tier views of a page (v1 or v2) and the digest of the rest.
func allVisible(t *testing.T, page []byte) string {
	t.Helper()
	top := decodePage(t, page)
	var b strings.Builder
	for _, k := range tierKeys {
		b.WriteString("== " + k + "\n")
		if tv, ok := top[k].(obj); ok {
			b.WriteString(tiersVisible(tv))
		}
	}
	return b.String() + restDigest(top, tierKeys...)
}

func TestBigFixtureShape(t *testing.T) {
	page := bigPageV1(t)
	var p struct {
		Tiers *tiersView `json:"short_put_tiers"`
	}
	if err := json.Unmarshal(page, &p); err != nil {
		t.Fatal(err)
	}
	rows := 0
	for _, tv := range p.Tiers.Tiers {
		rows += len(tv.Rows)
	}
	if rows != bigCompanies*bigPerCompany || p.Tiers.ByCompany == nil || len(p.Tiers.ByCompany.Blocks) != bigCompanies {
		t.Fatalf("rows = %d, by_company = %v", rows, p.Tiers.ByCompany != nil)
	}
}

func TestBigVisibleGolden(t *testing.T) {
	got := pageVisible(t, bigPage(t))
	const path = "testdata/big_visible.golden.txt"
	if *updateBig {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		g, w := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for i := 0; i < len(g) && i < len(w); i++ {
			if g[i] != w[i] {
				t.Fatalf("visible content differs at line %d:\n got: %s\nwant: %s", i+1, g[i], w[i])
			}
		}
		t.Fatalf("visible content has %d lines, golden %d", len(g), len(w))
	}
}

func TestBigVisibleStable(t *testing.T) {
	if a, b := pageVisible(t, bigPage(t)), pageVisible(t, bigPage(t)); a != b {
		t.Fatal("the extractor is not deterministic")
	}
}

// ---- byte composition ----------------------------------------------------------------------------------------

// composition measures short_put_tiers of a page by field: for the label, hint and gloss texts the bytes spent
// beyond the first occurrence of each distinct text ("repeated"), and the bytes of whole fields by path.
type composition struct {
	total, tiers                      int
	label, hint, gloss                [2]int // [all bytes, bytes of repeats]
	rowsBytes, rowCount               int
	unusedBytes                       map[string]int
	fieldBytes                        map[string]int
	distinctLabel, distinctHint, nGls int
}

// webReads are the row paths (arrays flattened to []) the web reads; anything else under a row is unused.
var webReads = map[string]bool{
	"id": true, "tier": true, "contract": true, "margin": true, "below_spot": true, "premium": true,
	"badges": true, "notes": true, "fields": true, "line": true,
}

func measure(t *testing.T, page []byte) composition {
	t.Helper()
	var top map[string]json.RawMessage
	if err := json.Unmarshal(page, &top); err != nil {
		t.Fatal(err)
	}
	c := composition{total: len(page), tiers: len(top["short_put_tiers"]), unusedBytes: map[string]int{}, fieldBytes: map[string]int{}}
	dec := json.NewDecoder(bytes.NewReader(top["short_put_tiers"]))
	dec.UseNumber()
	var tv obj
	if err := dec.Decode(&tv); err != nil {
		t.Fatal(err)
	}
	seen := map[string]map[string]bool{"label": {}, "hint": {}, "gloss": {}}
	size := func(x any) int { b, _ := json.Marshal(x); return len(b) }
	count := func(kind string, s any, acc *[2]int) {
		str, ok := s.(string)
		if !ok {
			return
		}
		n := len(`"`+kind+`":`) + size(str) + 1
		acc[0] += n
		if seen[kind][str] {
			acc[1] += n
		}
		seen[kind][str] = true
	}
	var walk func(path string, x any)
	walk = func(path string, x any) {
		switch y := x.(type) {
		case obj:
			for k, val := range y {
				p := path + "." + k
				switch k {
				case "label":
					count("label", val, &c.label)
				case "hint":
					count("hint", val, &c.hint)
				case "gloss":
					count("gloss", val, &c.gloss)
				}
				walk(p, val)
			}
		case []any:
			for _, e := range y {
				walk(path+"[]", e)
			}
		}
	}
	walk("", tv)
	c.distinctLabel, c.distinctHint, c.nGls = len(seen["label"]), len(seen["hint"]), len(seen["gloss"])
	for _, it := range arr(tv, "tiers") {
		for _, r := range arr(it.(obj), "rows") {
			c.rowCount++
			c.rowsBytes += size(r)
			for k, val := range r.(obj) {
				c.fieldBytes[k] += size(val)
				if !webReads[k] {
					c.unusedBytes[k] += size(val)
				}
			}
		}
	}
	return c
}

// TestBigByteComposition measures the page as it was before v2 (the v1 page of the same view model), so the
// numbers stay those the v2 shape was designed from.
func TestBigByteComposition(t *testing.T) {
	page := bigPageV1(t)
	c := measure(t, page)
	keys := func(m map[string]int) []string {
		var ks []string
		for k := range m {
			ks = append(ks, k)
		}
		sort.Slice(ks, func(i, j int) bool { return m[ks[i]] > m[ks[j]] })
		return ks
	}
	t.Logf("page %d bytes; short_put_tiers %d (%.1f%%); %d rows, %d bytes of rows (%.1f%% of tiers)",
		c.total, c.tiers, 100*float64(c.tiers)/float64(c.total), c.rowCount, c.rowsBytes, 100*float64(c.rowsBytes)/float64(c.tiers))
	rep := func(name string, a [2]int, distinct int) {
		t.Logf("%-6s all %9d bytes, repeats %9d bytes (%.1f%% of tiers), %d distinct texts", name, a[0], a[1], 100*float64(a[1])/float64(c.tiers), distinct)
	}
	rep("label", c.label, c.distinctLabel)
	rep("hint", c.hint, c.distinctHint)
	rep("gloss", c.gloss, c.nGls)
	for _, k := range keys(c.fieldBytes) {
		t.Logf("row field %-10s %9d bytes (%.1f%% of tiers) unused-by-web=%v", k, c.fieldBytes[k], 100*float64(c.fieldBytes[k])/float64(c.tiers), !webReads[k])
	}
	// The measurement itself must hold up: repeats are a part of the whole and the rows are most of the page.
	if c.label[1] > c.label[0] || c.hint[1] > c.hint[0] || c.gloss[1] > c.gloss[0] {
		t.Fatal("repeats exceed totals")
	}
	if c.rowCount != bigCompanies*bigPerCompany {
		t.Fatalf("rows = %d", c.rowCount)
	}
	if c.tiers < 2<<20 {
		t.Fatalf("the fixture is too small to represent the page: short_put_tiers is %d bytes", c.tiers)
	}
}
