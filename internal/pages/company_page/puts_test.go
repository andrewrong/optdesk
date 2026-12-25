package company_page_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/company_page"
)

type putsDoc struct {
	Puts *struct {
		Sentence string     `json:"sentence"`
		Reason   string     `json:"reason"`
		Footnote string     `json:"footnote"`
		Columns  []string   `json:"columns"`
		Rows     []putsLine `json:"rows"`
		Link     *struct{ Label, Path string }
	} `json:"puts"`
}

type putsLine struct{ Contract, Premium, Yield, Below, Zone, Mark string }

func fit(strike, expiry, premium, yield, below string) company_page.PutContract {
	return company_page.PutContract{Strike: strike, Expiry: contracts.Day(expiry), Premium: premium,
		Yield: yield + "%", YieldPct: yield, Below: below + "%"}
}

func putsOf(t *testing.T, fits []company_page.PutContract, edit func(*company_page.Input)) putsDoc {
	t.Helper()
	in := input(t, "141.83") // the buy zone is 106 to 113, the next report 2027-02-24
	in.Puts = func(context.Context, []string, string, contracts.Day) (company_page.PutsRead, error) {
		return company_page.PutsRead{Total: 14, Quote: "12-24 开盘后扫描 10:05", Path: "/options/candidates?company=7", Fits: fits}, nil
	}
	if edit != nil {
		edit(&in)
	}
	b, err := company_page.Build(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var d putsDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if d.Puts == nil {
		t.Fatalf("no puts block: %s", b)
	}
	return d
}

func (d putsDoc) contracts() string {
	out := []string{}
	for _, r := range d.Puts.Rows {
		out = append(out, r.Contract)
	}
	return strings.Join(out, ",")
}

func TestCompanyPutsBuyZoneFirst(t *testing.T) {
	// covers: A4
	t.Parallel()
	d := putsOf(t, []company_page.PutContract{
		fit("127", "2027-01-15", "168", "21.9", "11.8"), fit("105", "2027-01-29", "20", "3.0", "26.1"),
		fit("110", "2027-01-29", "70", "6.5", "23.1"), fit("125", "2027-01-29", "239", "19.4", "13.7"),
		fit("120", "2027-01-29", "100", "9.0", "16.0"),
	}, nil)
	if got := d.contracts(); got != "110 · 1-29,127 · 1-15,125 · 1-29" {
		t.Fatalf("rows %q (%s)", got, d.Puts.Reason)
	}
	want := putsLine{Contract: "110 · 1-29", Premium: "$70", Yield: "6.5%", Below: "23.1%", Zone: "在区内"}
	if d.Puts.Rows[0] != want {
		t.Errorf("first row %+v", d.Puts.Rows[0])
	}
	if got := d.Puts.Rows[1].Zone; got != "高 12%" {
		t.Errorf("zone of 127: %q", got)
	}
	if want := "真想接股票，选 110：被指派就在买入区里，年化 6.5%。127 和 125 年化更高，代价是可能用高于买入区的价格接货。"; d.Puts.Sentence != want {
		t.Errorf("sentence %q", d.Puts.Sentence)
	}
	if want := "报价：12-24 开盘后扫描 10:05。3 张都在下次财报 2027 年 2 月 24 日之前到期。"; d.Puts.Footnote != want {
		t.Errorf("footnote %q", d.Puts.Footnote)
	}
	if d.Puts.Link == nil || d.Puts.Link.Label != "看全部 14 张" || d.Puts.Link.Path != "/options/candidates?company=7" {
		t.Errorf("link %+v", d.Puts.Link)
	}
}

func TestCompanyPutsNoneInBuyZone(t *testing.T) {
	// covers: A5
	t.Parallel()
	late := fit("127", "2027-03-19", "500", "21.9", "11.8")
	d := putsOf(t, []company_page.PutContract{
		fit("120", "2027-01-29", "100", "9.0", "16.0"), late, fit("125", "2027-01-29", "239", "19.4", "13.7"),
		fit("130", "2027-01-29", "90", "8.0", "9.0"),
	}, nil)
	if got := d.contracts(); got != "127 · 3-19,125 · 1-29,120 · 1-29" {
		t.Fatalf("rows %q", got)
	}
	if !strings.HasPrefix(d.Puts.Sentence, "没有落在买入区里的合约。") {
		t.Errorf("sentence %q", d.Puts.Sentence)
	}
	if d.Puts.Rows[0].Mark != "跨财报" || d.Puts.Rows[1].Mark != "" {
		t.Errorf("marks %+v", d.Puts.Rows)
	}
}

func TestCompanyPutsReasons(t *testing.T) {
	t.Parallel()
	read := func(r company_page.PutsRead, err error) func(*company_page.Input) {
		return func(in *company_page.Input) {
			in.Puts = func(context.Context, []string, string, contracts.Day) (company_page.PutsRead, error) { return r, err }
		}
	}
	for name, tc := range map[string]struct {
		edit   func(*company_page.Input)
		reason string
	}{
		"no reader": {func(in *company_page.Input) { in.Puts = nil }, "没有接上"},
		"failed":    {read(company_page.PutsRead{}, errors.New("boom")), "失败"},
		"no rows":   {read(company_page.PutsRead{}, nil), "没有候选"},
		"none fits": {read(company_page.PutsRead{Total: 3}, nil), "没有适合的合约"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := putsOf(t, nil, tc.edit)
			if !strings.Contains(d.Puts.Reason, tc.reason) || len(d.Puts.Rows) != 0 {
				t.Errorf("reason %q rows %v", d.Puts.Reason, d.Puts.Rows)
			}
		})
	}
}
