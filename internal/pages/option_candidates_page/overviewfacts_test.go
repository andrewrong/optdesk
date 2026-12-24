package option_candidates_page

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

type ovFacts struct {
	Companies []map[string]any `json:"companies"`
}

// covers: A1
func TestOverviewCompanyReason(t *testing.T) {
	t.Parallel()
	c, _, _ := overviewScenario()
	c.Valuation, c.Buy = nil, nil // DDD (10) has no buy price and is in no company block
	want := map[string]string{
		"9":  "有 2 个合约能卖，但都不在筛选范围内",
		"10": "没有买入价",
	}
	for _, cp := range overviewOf[ovFacts](t, c, "short_put_tiers").Companies {
		key, _ := cp["key"].(string)
		got, present := cp["reason"]
		if !present {
			t.Errorf("%s has no reason property", key)
			continue
		}
		if head, ok := want[key]; ok {
			if text, _ := got.(string); !strings.HasPrefix(text, head) {
				t.Errorf("%s reason = %v, want %q...", key, got, head)
			}
		} else if got != nil {
			t.Errorf("sellable %s reason = %v, want null", key, got)
		}
	}
}

// covers: A2
func TestOverviewCompanyCarriesStripFacts(t *testing.T) {
	t.Parallel()
	c, _, _ := overviewScenario()
	c.Valuation, c.Buy = nil, nil      // DDD (10) has no strip
	c.PutDistance = PutDistanceRules{} // the test config turns the distance rule off; zero is the defaults
	at := time.Date(2026, 11, 9, 20, 59, 0, 0, time.UTC)
	c.CurrentPrice = func(context.Context, string) (shared.CurrentPrice, bool, error) {
		return shared.CurrentPrice{Price: "99.00", At: at, Stale: true}, true, nil
	}
	strips := map[string]companyView{}
	for _, cv := range buildTiersOf(t, c).Companies {
		strips[cv.Key] = cv
	}
	got := map[string]map[string]any{}
	for _, cp := range overviewOf[ovFacts](t, c, "short_put_tiers").Companies {
		key, _ := cp["key"].(string)
		got[key] = cp
	}
	// AAA has its price within 1.1 times its buy price: the 95 and 100 puts are within 5% of it.
	hidden := map[string]any{"7": "离现价不足 5% 已隐藏 2 个（现价接近合理价，已放宽）", "9": nil, "10": nil}
	tickers := map[string]string{"7": "AAA", "9": "CCC", "10": "DDD"}
	for key, ticker := range tickers {
		cp := got[key]
		for name, want := range map[string]any{
			"spot_note": "2026-11-09 20:59", "spot_stale": true, "hidden_text": hidden[key],
			"all_url": "/options/candidates?company=" + key, "stock_url": "/options/stock/" + ticker,
		} {
			if v, ok := cp[name]; !ok || v != want {
				t.Errorf("%s %s = %v (present %v), want %v", key, name, v, ok, want)
			}
		}
		quote, _ := cp["quote_at"].(string)
		if quote == "" {
			t.Errorf("%s quote_at = %v", key, cp["quote_at"])
		}
		if strip, ok := strips[key]; ok && (quote != deref(strip.QuoteAt) || cp["all_url"] != strip.AllURL) {
			t.Errorf("%s differs from its strip %+v", key, strip)
		}
	}
}

// covers: A3
func TestOverviewInRangeRowsHaveFields(t *testing.T) {
	t.Parallel()
	// DDD (10) has no buy price: its first row fits and is in range.
	withFitting := func(noBuyAtAll bool) (Config, optiontierapi.Result, []string) {
		c, res, k := overviewScenarioWith(func(rows []store.Candidate, vs []optiontierapi.Verdict) {
			for i := range rows {
				if noBuyAtAll {
					rows[i].BuyPrice = nil
				}
			}
			rows[1].Marks = `["wide_spread_limit"]`
			vs[10], vs[11] = fitsVerdict(vs[10].Key), fitsVerdict(vs[11].Key)
		})
		c.Valuation, c.Buy = nil, nil
		i := slices.IndexFunc(res.Blocks, func(b optiontierapi.CompanyBlock) bool { return b.Company == "10" })
		res.Blocks[i].InRange, res.Blocks[i].OutRange = []string{k[10]}, []string{k[11]}
		return c, res, k
	}
	// With no buy price anywhere no company has a strip, so the page has the tier layout and no by_company.
	for name, noBuyAtAll := range map[string]bool{"by company": false, "no company block": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, res, k := withFitting(noBuyAtAll)
			b, err := Build(context.Background(), c, nil, buildDay, testNow)
			if err != nil {
				t.Fatal(err)
			}
			var page struct {
				Tiers struct {
					Tiers []struct {
						Rows []struct {
							ID     string `json:"id"`
							Fields []any  `json:"fields"`
						} `json:"rows"`
					} `json:"tiers"`
				} `json:"short_put_tiers"`
			}
			if err := json.Unmarshal(b, &page); err != nil {
				t.Fatal(err)
			}
			fields := map[string]int{}
			for _, tv := range page.Tiers.Tiers {
				for _, r := range tv.Rows {
					fields[r.ID] = len(r.Fields)
				}
			}
			for _, cb := range res.Blocks {
				for _, id := range cb.InRange {
					if fields[id] == 0 {
						t.Errorf("in-range row %s of %s has no fields", id, cb.Company)
					}
				}
			}
			if !noBuyAtAll {
				for _, id := range []string{k[3], k[8], k[9], k[11]} {
					if fields[id] != 0 {
						t.Errorf("out-of-range row %s has %d fields", id, fields[id])
					}
				}
			}
		})
	}
}

// covers: A4
func TestOverviewDefaultTier(t *testing.T) {
	t.Parallel()
	allCheck := func(_ []store.Candidate, vs []optiontierapi.Verdict) {
		for i := range vs {
			vs[i] = checkVerdict(vs[i].Key, "no_open_interest")
		}
	}
	// The only fitting row is row 8 of CCC, which is out of range.
	fitsOutOfRange := func(rows []store.Candidate, vs []optiontierapi.Verdict) {
		allCheck(rows, vs)
		vs[8] = fitsVerdict(vs[8].Key)
	}
	for name, tc := range map[string]struct {
		edit    func([]store.Candidate, []optiontierapi.Verdict)
		company string
		want    string
	}{
		"a fitting row in range":        {want: "fits"},
		"no fitting row":                {edit: allCheck, want: "all"},
		"fitting row only out of range": {edit: fitsOutOfRange, want: "all"},
		"one company":                   {company: "7", want: "all"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c, _, _ := overviewScenarioWith(tc.edit)
			c.Company = tc.company
			got := overviewOf[struct {
				DefaultTier string `json:"default_tier"`
			}](t, c, "short_put_tiers")
			if got.DefaultTier != tc.want {
				t.Errorf("default_tier = %q, want %q", got.DefaultTier, tc.want)
			}
		})
	}
}

// covers: A5
func TestTextsBuyPriceIsReference(t *testing.T) {
	t.Parallel()
	c, _, _ := overviewScenario()
	c.Valuation, c.Buy = nil, nil // DDD has no buy price, so the page has the buy hint
	b, err := Build(context.Background(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	type text struct{ Tier, ID, Text, Explain string }
	var page struct {
		Subtitle string `json:"subtitle"`
		Tiers    struct {
			BuyHint   string `json:"buy_hint"`
			Tiers     []text `json:"tiers"`
			Legend    []text `json:"legend"`
			ByCompany struct {
				Legend []text `json:"legend"`
			} `json:"by_company"`
			Overview struct {
				Companies []struct{ Key, Reason string } `json:"companies"`
				Texts     struct {
					CompaniesNote string `json:"companies_note"`
				} `json:"texts"`
			} `json:"overview"`
		} `json:"short_put_tiers"`
	}
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	tiers := page.Tiers
	said := map[string]string{"subtitle": page.Subtitle, "buy_hint": tiers.BuyHint}
	for _, tv := range tiers.Tiers {
		if tv.ID == "fits" || tv.ID == "check" {
			said[tv.ID+" explain"] = tv.Explain
		}
	}
	for _, l := range tiers.Legend {
		if l.Tier == "fits" || l.Tier == "check" {
			said[l.Tier+" legend"] = l.Text
		}
	}
	if len(said) != 6 {
		t.Fatalf("texts = %v", said)
	}
	for name, s := range said {
		if !strings.Contains(s, "参考") {
			t.Errorf("%s does not call the buy price a reference: %s", name, s)
		}
		for _, bad := range []string{"有买入价、", "有买入价；", "有了买入价", "才会被评判", "买入价、价外", "折叠"} {
			if strings.Contains(s, bad) {
				t.Errorf("%s still says %q: %s", name, bad, s)
			}
		}
	}
	foldNotes := map[string]string{}
	for _, l := range tiers.ByCompany.Legend {
		if l.Tier == "folded" {
			foldNotes["folded legend"] = l.Text
		}
	}
	for _, cp := range tiers.Overview.Companies {
		if cp.Key == "9" {
			foldNotes["out of band reason"] = cp.Reason
		}
	}
	checkPointsAtAll(t, foldNotes)
	if note := tiers.Overview.Texts.CompaniesNote; !strings.Contains(note, "点代码跳到下面这家的合约") {
		t.Errorf("companies_note = %q", note)
	}
}

// checkPointsAtAll: both notes send the reader to "all", not to a fold.
func checkPointsAtAll(t *testing.T, notes map[string]string) {
	t.Helper()
	for _, name := range []string{"folded legend", "out of band reason"} {
		if !strings.Contains(notes[name], "切到“全部”看每个合约的原因") || strings.Contains(notes[name], "折叠") {
			t.Errorf("%s = %q", name, notes[name])
		}
	}
}
