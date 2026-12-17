package option_candidates_page

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// fundsFake judges each row by its strike: 85.00 is margin ok, 90.00 margin high, 80.00 margin short, 70.00
// cash ok on a cash account, anything else unknown. The source of the margin cells is source.
func fundsFake(source string) *fakeTierer {
	return &fakeTierer{fn: func(in optiontierapi.Input) optiontierapi.Result {
		var vs []optiontierapi.Verdict
		for _, r := range in.Rows {
			v := fitsVerdict(r.Key)
			v.Cash = []optiontierapi.CashCell{{Alias: "A", Verdict: "unknown", Why: "no_cash"}}
			v.FitAlias, v.Funds = "", optiontierapi.FundsUnknown
			margin := func(level, usage string) {
				v.Funds = "margin_" + level
				v.Cash = []optiontierapi.CashCell{{Alias: "A", Verdict: "fits", Source: source, Usage: usage, Level: level}}
				v.FitAlias = "A"
				if level == "short" {
					v.Cash[0].Verdict, v.FitAlias, v.Tier = "short", "", "check"
				}
			}
			switch r.Strike {
			case "85.00":
				margin("ok", "0.4137")
			case "90.00":
				margin("high", "0.6137")
			case "80.00":
				margin("short", "0.7137")
			case "70.00":
				v.Funds, v.FitAlias = optiontierapi.FundsCashOK, "A"
				v.Cash = []optiontierapi.CashCell{{Alias: "A", Verdict: "fits", Free: "120000.00", Committed: "0.00"}}
			}
			vs = append(vs, v)
		}
		res := resultOf(vs...)
		res.Companies = []optiontierapi.CompanyCount{{Company: "7", Fits: len(vs)}}
		return res
	}}
}

func fundsConfig(t *testing.T, tr optiontierapi.Tierer, strikes ...string) Config {
	t.Helper()
	var rows []store.Candidate
	for i, s := range strikes {
		rows = append(rows, tierPut(i+1, "ok", s, "0.42"))
	}
	c := tierConfig(rows, tr)
	c.Figures = &tierFigs{}
	c.Readings = allReadings("2026-11-09")
	c.Account, c.Aliases = &fakeAccount{values: cashAt("A", "2026-11-09", "120000.00")}, []string{"A"}
	return c
}

// idOf is the instrument id inside a row id such as cand-short_put-3-0 or tier-short_put-3-0.
func idOf(id string) string { return strings.Split(id, "-")[2] }

// fundsPage builds the page and returns the list cell of each row by instrument id and the tier row of each id.
func fundsPage(t *testing.T, c Config) (map[string]outCell, map[string]tierRow) {
	t.Helper()
	b, err := buildV1(t.Context(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Groups []outGroup `json:"groups"`
		Tiers  *tiersView `json:"short_put_tiers"`
	}
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	cells := map[string]outCell{}
	for _, g := range p.Groups {
		if g.Kind != "short_put" || g.Main == nil {
			continue
		}
		for _, r := range g.Main.Rows {
			cells[idOf(r.ID)] = r.Cells["fit"]
		}
	}
	rows := map[string]tierRow{}
	if p.Tiers != nil {
		for _, tr := range p.Tiers.Tiers {
			for _, r := range tr.Rows {
				rows[idOf(r.ID)] = r
			}
		}
	}
	return cells, rows
}

// covers: A4
func TestListFundsMatchesTier(t *testing.T) {
	t.Parallel()
	c := fundsConfig(t, fundsFake("real"), "85.00", "90.00", "80.00", "70.00", "60.00")
	cells, rows := fundsPage(t, c)
	want := map[string]string{"1": "保证金够", "2": "保证金偏高", "3": "保证金不够", "4": "现金够", "5": "未知"}
	for id, word := range want {
		if got := cells[id].Text; got != word {
			t.Errorf("row %s: list funds = %q, want %q (cell %+v)", id, got, word, cells[id])
		}
		f := fieldByID(rows[id], fieldCashID)
		if f == nil || f.Value == nil || !strings.Contains(*f.Value, word) {
			t.Errorf("row %s: tier funds field = %+v, want it to say %q", id, f, word)
		}
	}
}

// covers: A5
func TestFundsEstimateMarked(t *testing.T) {
	t.Parallel()
	est, estRows := fundsPage(t, fundsConfig(t, fundsFake("estimate"), "85.00"))
	realCells, realRows := fundsPage(t, fundsConfig(t, fundsFake("real"), "85.00"))
	line := func(rows map[string]tierRow) string {
		f := fieldByID(rows["1"], fieldCashID)
		if f == nil || len(f.Badges) == 0 {
			t.Fatalf("no funds line: %+v", f)
		}
		return f.Badges[0].Label
	}
	if l := line(estRows); !strings.Contains(l, "估算") {
		t.Errorf("estimate line = %q, want it to say 估算", l)
	}
	if l := line(realRows); strings.Contains(l, "估算") || !strings.Contains(l, "41.37%") {
		t.Errorf("real line = %q, want usage 41.37%% and no 估算", l)
	}
	if !strings.Contains(strings.Join(est["1"].Badges, ","), "估算") || strings.Contains(strings.Join(realCells["1"].Badges, ","), "估算") {
		t.Errorf("list cells: estimate %+v, real %+v", est["1"], realCells["1"])
	}
}

func TestMarginBadgesHaveChineseLabels(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]string{"margin_high": "保证金偏高", "margin_short": "保证金不够"} {
		if got := badgeTexts[code].label; got != want || badgeTexts[code].gloss == "" {
			t.Errorf("%s: label %q gloss %q, want label %q", code, got, badgeTexts[code].gloss, want)
		}
	}
}
