package option_candidates_page

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// twoCompanies are four puts of company 7 (spot 100, two inside the 10% distance) and one put of company 8.
func twoCompanies() []store.Candidate {
	rows := usPuts("100", "80", "95.00", "91.00", "90.00", "85.00")
	other := tierPut(9, "ok", "40.00", "0.30")
	other.UnderlyingID, other.Spot, other.BuyPrice = 8, new("50"), new("30")
	return append(rows, other)
}

type viewPage struct {
	Groups      []outGroup `json:"groups"`
	Gaps        []gap      `json:"gaps"`
	CompanyView *struct {
		Key     string `json:"key"`
		Text    string `json:"text"`
		BackURL string `json:"back_url"`
		Total   int    `json:"total"`
	} `json:"company_view"`
	Tiers *struct {
		Companies []struct {
			Key    string `json:"key"`
			AllURL string `json:"all_url"`
		} `json:"companies"`
	} `json:"short_put_tiers"`
}

func viewOf(t *testing.T, c Config) viewPage {
	t.Helper()
	b, err := buildV1(t.Context(), c, nil, buildDay, testNow)
	if err != nil {
		t.Fatal(err)
	}
	var p viewPage
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func putRows(p viewPage) int {
	n := 0
	for _, tb := range []*outTable{p.Groups[0].Main, p.Groups[0].Other} {
		if tb != nil {
			n += len(tb.Rows)
		}
	}
	return n
}

// covers: A2
func TestCompanyViewAllRows(t *testing.T) {
	t.Parallel()
	c := withRule(tierConfig(twoCompanies(), fitsAll("7")))
	c.Company = "7"
	p := viewOf(t, c)
	if got := putRows(p); got != 4 {
		t.Errorf("group rows = %d, want all 4 puts of company 7 and none of company 8", got)
	}
	if p.CompanyView == nil || p.CompanyView.Key != "7" || p.CompanyView.Total != 4 ||
		!strings.Contains(p.CompanyView.Text, "AAA") || !strings.Contains(p.CompanyView.Text, "4") ||
		p.CompanyView.BackURL != "/options/candidates" {
		t.Errorf("company_view = %+v, want key 7, 4 rows, ticker AAA, back url", p.CompanyView)
	}
	if p.Tiers == nil || len(p.Tiers.Companies) != 1 || p.Tiers.Companies[0].Key != "7" {
		t.Errorf("tier companies = %+v, want only company 7", p.Tiers)
	}
}

// covers: A2
func TestCompanyAllURLInDefaultView(t *testing.T) {
	t.Parallel()
	p := viewOf(t, withRule(tierConfig(twoCompanies(), fitsAll("7"))))
	if p.CompanyView != nil {
		t.Errorf("company_view = %+v on the default page, want none", p.CompanyView)
	}
	if p.Tiers == nil || len(p.Tiers.Companies) == 0 || p.Tiers.Companies[0].AllURL != "/options/candidates?company=7" {
		t.Errorf("tier companies = %+v, want all_url /options/candidates?company=7", p.Tiers)
	}
}

// covers: A3
func TestUnknownCompanyGivesWholePageAndGap(t *testing.T) {
	t.Parallel()
	c := withRule(tierConfig(twoCompanies(), fitsAll("7")))
	c.Company = "999"
	p := viewOf(t, c)
	if p.CompanyView != nil || putRows(p) != 3 {
		t.Errorf("company_view = %+v, rows = %d, want the default page with 3 visible puts", p.CompanyView, putRows(p))
	}
	found := false
	for _, g := range p.Gaps {
		found = found || g.Reason == "unknown_company"
	}
	if !found {
		t.Errorf("gaps = %+v, want unknown_company", p.Gaps)
	}
}
