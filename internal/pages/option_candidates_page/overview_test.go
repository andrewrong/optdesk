package option_candidates_page

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/andrewrong/optdesk/internal/compute/optionshortlistapi"
	"github.com/andrewrong/optdesk/internal/compute/optiontier"
	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// The overview as it is sent, decoded without the page's own types.
type ovPair struct {
	Main string  `json:"main"`
	Sub  *string `json:"sub"`
}

type ovRow struct {
	ID   string `json:"id"`
	Tier struct {
		ID    string `json:"id"`
		Word  string `json:"word"`
		Glyph string `json:"glyph"`
	} `json:"tier"`
	InRange   bool    `json:"in_range"`
	OutReason *string `json:"out_reason"`
	Contract  struct {
		Strike string `json:"strike"`
		Expiry string `json:"expiry"`
		DTE    string `json:"dte"`
	} `json:"contract"`
	Margin    ovPair  `json:"margin"`
	BelowSpot ovPair  `json:"below_spot"`
	Premium   ovPair  `json:"premium"`
	Yield     *string `json:"yield"`
	Flags     struct {
		BelowBuy bool `json:"below_buy"`
		Earnings bool `json:"earnings_before_expiry"`
	} `json:"flags"`
}

type ovGroup struct {
	Key    string  `json:"key"`
	Rows   []ovRow `json:"rows"`
	Orders struct {
		Yield     []string `json:"yield"`
		Margin    []string `json:"margin"`
		BelowSpot []string `json:"below_spot"`
	} `json:"orders"`
}

type ovDoc struct {
	Groups []ovGroup `json:"groups"`
}

// overviewScenario is blockScenario with the overview fields of every block set, in orders no sort would give.
// The keys are those of the twelve rows: company 7 has 0-4, 8 has 5-7, 9 has 8-9, 10 has 10-11.
func overviewScenario() (Config, optiontierapi.Result, []string) { return overviewScenarioWith(nil) }

// overviewScenarioWith is overviewScenario after edit, as blockScenarioWith has it.
func overviewScenarioWith(edit func([]store.Candidate, []optiontierapi.Verdict)) (Config, optiontierapi.Result, []string) {
	c, res := blockScenarioWith(edit)
	var k []string
	for _, v := range res.Verdicts {
		k = append(k, v.Key)
	}
	set := func(company string, in, out, margin, below []int, best, vsBuy string) {
		pick := func(at []int) []string {
			ids := []string{}
			for _, i := range at {
				ids = append(ids, k[i])
			}
			return ids
		}
		i := slices.IndexFunc(res.Blocks, func(b optiontierapi.CompanyBlock) bool { return b.Company == company })
		b := &res.Blocks[i]
		b.InRange, b.OutRange, b.ByMargin, b.ByBelowSpot = pick(in), pick(out), pick(margin), pick(below)
		b.BestInRange, b.SpotVsBuyPct = best, vsBuy
	}
	set("7", []int{0, 2, 1, 4}, []int{3}, []int{4, 1, 2, 0, 3}, []int{2, 0, 4, 1, 3}, "30.8412", "57.2100")
	set("9", nil, []int{9, 8}, []int{8, 9}, []int{9, 8}, "", "-3.6000")
	set("8", []int{7, 6}, []int{5}, []int{6, 7, 5}, []int{7, 6, 5}, "9.0000", "225.0000")
	set("10", nil, []int{11, 10}, []int{10, 11}, []int{11, 10}, "", "")
	return c, res, k
}

// overviewOf is the overview of the property name of the page Build sends for c.
func overviewOf[T any](t *testing.T, c Config, name string) T {
	t.Helper()
	b, err := Build(context.Background(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	var page map[string]json.RawMessage
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	var view struct {
		Overview *T `json:"overview"`
	}
	if err := json.Unmarshal(page[name], &view); err != nil {
		t.Fatal(err)
	}
	if view.Overview == nil {
		t.Fatalf("%s has no overview", name)
	}
	return *view.Overview
}

// covers: A1
func TestOverviewGroupsCarryEveryTierRow(t *testing.T) {
	t.Parallel()
	c, _, _ := overviewScenario()
	want := map[string]map[string]int{}
	for _, tv := range buildTiersOf(t, c).Tiers {
		for _, r := range tv.Rows {
			if want[r.Company] == nil {
				want[r.Company] = map[string]int{}
			}
			want[r.Company][r.ID]++
		}
	}
	ov := overviewOf[ovDoc](t, c, "short_put_tiers")
	if len(ov.Groups) != len(want) {
		t.Fatalf("%d groups, want %d", len(ov.Groups), len(want))
	}
	for _, g := range ov.Groups {
		got := map[string]int{}
		for _, r := range g.Rows {
			got[r.ID]++
			if r.Contract.Strike == "" || r.Contract.Expiry == "" || r.Contract.DTE == "" ||
				r.Margin.Main == "" || r.BelowSpot.Main == "" || r.Premium.Main == "" {
				t.Errorf("%s row %s has an empty cell: %+v", g.Key, r.ID, r)
			}
			if r.Tier.ID == "" || r.Tier.Word == "" || r.Tier.Glyph == "" {
				t.Errorf("%s row %s tier = %+v", g.Key, r.ID, r.Tier)
			}
		}
		if !maps.Equal(got, want[g.Key]) {
			t.Errorf("%s rows %v, want %v", g.Key, got, want[g.Key])
		}
	}
}

// covers: A2
func TestOverviewCopiesComputeOrders(t *testing.T) {
	t.Parallel()
	c, res, k := overviewScenario()
	ov := overviewOf[ovDoc](t, c, "short_put_tiers")
	var got []string
	for _, g := range ov.Groups {
		got = append(got, g.Key)
	}
	if want := []string{"7", "9", "8", "10"}; !slices.Equal(got, want) {
		t.Fatalf("companies = %v, want the order of Blocks %v", got, want)
	}
	for i, g := range ov.Groups {
		b := res.Blocks[i]
		all := slices.Concat(b.InRange, b.OutRange)
		var ids []string
		for _, r := range g.Rows {
			ids = append(ids, r.ID)
			if in := slices.Contains(b.InRange, r.ID); r.InRange != in {
				t.Errorf("%s row %s in_range = %v, want %v", g.Key, r.ID, r.InRange, in)
			}
			if r.InRange != (r.OutReason == nil) {
				t.Errorf("%s row %s in_range %v, out_reason %v", g.Key, r.ID, r.InRange, r.OutReason)
			}
		}
		if !slices.Equal(ids, all) || !slices.Equal(g.Orders.Yield, all) {
			t.Errorf("%s rows %v yield %v, want %v", g.Key, ids, g.Orders.Yield, all)
		}
		if !slices.Equal(g.Orders.Margin, b.ByMargin) || !slices.Equal(g.Orders.BelowSpot, b.ByBelowSpot) {
			t.Errorf("%s orders = %+v, want %v %v", g.Key, g.Orders, b.ByMargin, b.ByBelowSpot)
		}
	}
	// The reasons are those of the folded rows: the grey reason or the stored strategy reason.
	want := map[string]string{
		k[3]: "价内", k[8]: "价外不足 5%", k[9]: "Delta 不在 0.15 到 0.30", k[5]: "价内", k[10]: "没有买入价", k[11]: "没有买入价",
	}
	reasons := map[string]string{}
	for _, g := range ov.Groups {
		for _, r := range g.Rows {
			if r.OutReason != nil {
				reasons[r.ID] = *r.OutReason
			}
		}
	}
	if !maps.Equal(reasons, want) {
		t.Errorf("reasons = %v, want %v", reasons, want)
	}
}

type ovCompanies struct {
	Companies []ovCompany `json:"companies"`
}

type ovCompany struct {
	Key     string `json:"key"`
	Ticker  string `json:"ticker"`
	Verdict struct {
		ID    string `json:"id"`
		Word  string `json:"word"`
		Glyph string `json:"glyph"`
		Tone  string `json:"tone"`
	} `json:"verdict"`
	Spot      string  `json:"spot"`
	BuyPrice  *string `json:"buy_price"`
	BuySource *struct {
		Label string `json:"label"`
	} `json:"buy_source"`
	SpotVsBuy *struct {
		Text string `json:"text"`
		Tone string `json:"tone"`
	} `json:"spot_vs_buy"`
	NextEarnings string            `json:"next_earnings"`
	BestYield    *string           `json:"best_yield"`
	Counts       map[string]string `json:"counts"`
	Anchor       string            `json:"anchor"`
}

// covers: A3
func TestOverviewCompanyRows(t *testing.T) {
	t.Parallel()
	// Row 1 of AAA is in the wide-spread tier and AAA reports on 2026-11-20.
	c, res := blockScenarioWith(func(rows []store.Candidate, _ []optiontierapi.Verdict) {
		rows[1].Marks = `["wide_spread_limit"]`
		for i := range 5 {
			rows[i].NextEarnings = new(contracts.Day("2026-11-20"))
		}
	})
	res.Blocks[0].BestInRange, res.Blocks[0].SpotVsBuyPct = "30.8412", "57.2100"
	res.Blocks[1].SpotVsBuyPct, res.Blocks[2].SpotVsBuyPct = "", "-3.6000"
	ov := overviewOf[ovCompanies](t, c, "short_put_tiers")
	var keys []string
	for _, cp := range ov.Companies {
		keys = append(keys, cp.Key)
		if cp.Anchor != cp.Key {
			t.Errorf("%s anchor = %q", cp.Key, cp.Anchor)
		}
	}
	if want := []string{"7", "9", "8", "10"}; !slices.Equal(keys, want) {
		t.Fatalf("companies = %v, want %v", keys, want)
	}
	checkFullCompany(t, ov.Companies[0])
	checkPartialCompanies(t, ov.Companies[1], ov.Companies[2], ov.Companies[3])
}

// checkFullCompany is the line of AAA, which has every cell.
func checkFullCompany(t *testing.T, aaa ovCompany) {
	t.Helper()
	if aaa.Ticker != "AAA" || aaa.Spot != "$96.50" || deref(aaa.BuyPrice) != "$90.00" || aaa.NextEarnings != "11-20" ||
		deref(aaa.BestYield) != "30.8%" || aaa.BuySource == nil || aaa.BuySource.Label != "手填" {
		t.Errorf("AAA = %+v", aaa)
	}
	if aaa.Verdict.ID != "sellable" || aaa.Verdict.Word != "有可卖" || aaa.Verdict.Glyph != "✓" || aaa.Verdict.Tone != "success" {
		t.Errorf("AAA verdict = %+v", aaa.Verdict)
	}
	if want := map[string]string{"fits": "3", "check": "0", "wide": "1", "grey": "1"}; !maps.Equal(aaa.Counts, want) {
		t.Errorf("AAA counts = %v, want %v", aaa.Counts, want)
	}
	if aaa.SpotVsBuy == nil || aaa.SpotVsBuy.Text != "高 57%" || aaa.SpotVsBuy.Tone != "warn" {
		t.Errorf("AAA spot_vs_buy = %+v", aaa.SpotVsBuy)
	}
}

// checkPartialCompanies are the lines that lack a figure: CCC without yield, BBB below its buy price, DDD without one.
func checkPartialCompanies(t *testing.T, ccc, bbb, ddd ovCompany) {
	t.Helper()
	if bbb.SpotVsBuy == nil || bbb.SpotVsBuy.Text != "低 4%" || bbb.SpotVsBuy.Tone != "success" {
		t.Errorf("BBB spot_vs_buy = %+v", bbb.SpotVsBuy)
	}
	if ccc.SpotVsBuy != nil || ccc.BestYield != nil || ccc.NextEarnings != "未知" {
		t.Errorf("CCC = %+v", ccc)
	}
	if ddd.BuyPrice != nil || ddd.BuySource != nil || ddd.Counts["grey"] != "2" {
		t.Errorf("DDD = %+v", ddd)
	}
}

type ovLabel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// covers: A4
func TestOverviewTexts(t *testing.T) {
	t.Parallel()
	c, _, _ := overviewScenario()
	c.Shortlist = &fakeShortlister{res: optionshortlistapi.Result{DTEMin: "23", DTEMax: "38", Bounds: testBounds}}
	got := overviewOf[struct {
		Texts struct {
			CompaniesTitle string    `json:"companies_title"`
			CompaniesNote  string    `json:"companies_note"`
			ContractsTitle string    `json:"contracts_title"`
			ContractsNote  string    `json:"contracts_note"`
			CompanyColumns []ovLabel `json:"company_columns"`
			Columns        []ovLabel `json:"columns"`
			GroupLabels    []ovLabel `json:"group_labels"`
			ScopeLabels    struct {
				InRange string `json:"in_range"`
				All     string `json:"all"`
			} `json:"scope_labels"`
			TierLabel     string    `json:"tier_label"`
			TierFilters   []ovLabel `json:"tier_filters"`
			FlagFilters   []ovLabel `json:"flag_filters"`
			SortLabel     string    `json:"sort_label"`
			Sorts         []ovLabel `json:"sorts"`
			EarningsBadge string    `json:"earnings_badge"`
			OutsideBadge  string    `json:"outside_badge"`
			RangeTitle    string    `json:"range_title"`
			Range         []struct {
				Label string `json:"label"`
				Value string `json:"value"`
			} `json:"range"`
		} `json:"texts"`
	}](t, c, "short_put_tiers").Texts
	line := func(in []ovLabel) string {
		var parts []string
		for _, l := range in {
			parts = append(parts, l.ID+"="+l.Label)
		}
		return strings.Join(parts, " ")
	}
	for name, want := range map[string][2]string{
		"company_columns": {line(got.CompanyColumns), "company=公司 verdict=结论 spot=现价 quote_time=报价时间 buy_price=买入价 spot_vs_buy=现价比闸门价 " +
			"next_earnings=下次财报 best_yield=最高年化 fits=适合 check=待查 wide=价差宽 grey=未判定"},
		"columns": {line(got.Columns), "tier=档位 strike=行权价 expiry=到期 margin=安全边际 below_spot=距现价 " +
			"premium=权利金/张 yield=年化 out_reason=不在范围的原因"},
		"group_labels": {line(got.GroupLabels), "spot=现价 quote=报价 buy_price=买入价 spot_vs_buy=现价比闸门价 next_earnings=财报 " +
			"best_yield=最高年化 fits=适合 check=待查 wide=价差宽 grey=未判定"},
		"tier_filters": {line(got.TierFilters), "all=全部 fits=适合 check=待查 wide_spread_limit=价差宽·需挂单"},
		"flag_filters": {line(got.FlagFilters), "below_buy=只看保本点低于买入价 earnings_before_expiry=排除到期前有财报"},
		"sorts":        {line(got.Sorts), "yield=年化 margin=安全边际 below_spot=距现价"},
		"words": {strings.Join([]string{got.CompaniesTitle, got.ContractsTitle, got.TierLabel, got.SortLabel,
			got.EarningsBadge, got.OutsideBadge, got.RangeTitle}, "|"),
			"公司一览|全部合约（按公司分组）|档位|组内排序|到期前财报|范围外|筛选范围（来自候选任务的设置）："},
	} {
		if want[0] != want[1] {
			t.Errorf("%s = %q, want %q", name, want[0], want[1])
		}
	}
	// 12 contracts, of which company 7 has four in range and company 8 two.
	if got.ScopeLabels.InRange != "筛选范围内 6" || got.ScopeLabels.All != "全部 12" {
		t.Errorf("scope_labels = %+v", got.ScopeLabels)
	}
	if got.CompaniesNote == "" || got.ContractsNote == "" {
		t.Errorf("notes = %q %q", got.CompaniesNote, got.ContractsNote)
	}
	list := listOf(t, c)
	if len(got.Range) != len(list.Filters) || len(got.Range) == 0 {
		t.Fatalf("range = %+v, filters %+v", got.Range, list.Filters)
	}
	for i, f := range list.Filters {
		if got.Range[i].Label != f.Label || got.Range[i].Value != f.Value {
			t.Errorf("range %d = %+v, want the short list filter %+v", i, got.Range[i], f)
		}
	}
}

// covers: A2
func TestOverviewCopiesRowMarks(t *testing.T) {
	t.Parallel()
	// Only the judge's marks say which rows are under the buy price or see earnings before expiry.
	c, _, _ := overviewScenarioWith(func(_ []store.Candidate, vs []optiontierapi.Verdict) {
		vs[0].UnderBuy, vs[1].EarningsBeforeExpiry, vs[2].YieldPct = true, true, ""
	})
	byID := map[string]ovRow{}
	for _, g := range overviewOf[ovDoc](t, c, "short_put_tiers").Groups {
		for _, r := range g.Rows {
			byID[r.ID] = r
		}
	}
	k := func(n int) ovRow { return byID["tier-short_put-"+strconv.Itoa(n)+"-"+strconv.Itoa(n-1)] }
	if f := k(1).Flags; !f.BelowBuy || f.Earnings {
		t.Errorf("row 1 flags = %+v", f)
	}
	if f := k(2).Flags; f.BelowBuy || !f.Earnings {
		t.Errorf("row 2 flags = %+v", f)
	}
	if y := k(1).Yield; y == nil || *y != "5.8%" {
		t.Errorf("row 1 yield = %v", y)
	}
	if y := k(3).Yield; y != nil {
		t.Errorf("row 3 yield = %q, want null", *y)
	}
}

// covers: A5
func TestOverviewRowSize(t *testing.T) {
	t.Parallel()
	ov := overviewOf[struct {
		Groups []struct {
			Rows []json.RawMessage `json:"rows"`
		} `json:"groups"`
	}](t, bigScenario(), "short_put_tiers")
	rows, largest := 0, 0
	for _, g := range ov.Groups {
		for _, r := range g.Rows {
			rows++
			largest = max(largest, len(r))
		}
	}
	if rows != bigCompanies*bigPerCompany {
		t.Fatalf("%d rows, want every one of %d", rows, bigCompanies*bigPerCompany)
	}
	t.Logf("largest overview row %d bytes", largest)
	if largest > 700 {
		t.Errorf("an overview row is %d bytes, want at most 700", largest)
	}
}

// covers: A6
func TestOverviewMatchesSchema(t *testing.T) {
	t.Parallel()
	us, _, _ := overviewScenario()
	jp, _ := jpConfig(t)
	jp.Tiers = optiontier.New(&fakeEval{})
	for name, tc := range map[string]struct {
		c    Config
		day  contracts.Day
		at   time.Time
		view string
	}{
		"us": {us, buildDay, testNow, "short_put_tiers"},
		"jp": {jp, usDay, jpNow, "short_put_tiers_jpy"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, err := Build(context.Background(), tc.c, nil, tc.day, tc.at)
			if err != nil {
				t.Fatal(err)
			}
			var page map[string]json.RawMessage
			if err := json.Unmarshal(b, &page); err != nil {
				t.Fatal(err)
			}
			var view struct {
				Overview *ovDoc `json:"overview"`
			}
			if err := json.Unmarshal(page[tc.view], &view); err != nil {
				t.Fatal(err)
			}
			if view.Overview == nil || len(view.Overview.Groups) == 0 {
				t.Fatalf("%s has no overview groups", tc.view)
			}
			v, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			if err := pageSchema(t).Validate(v); err != nil {
				t.Error(err)
			}
		})
	}
}
