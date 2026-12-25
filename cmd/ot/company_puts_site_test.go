package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// companyShortPut is oneShortPut that also answers the rows of one company, and records what it was asked.
type companyShortPut struct {
	oneShortPut
	asked *[]int
}

func (c companyShortPut) CompanyCandidates(ctx context.Context, day contracts.Day, kind, _ string,
	underlyings []int) ([]store.Candidate, bool, error) {
	rows, err := c.Candidates(ctx, day, kind)
	*c.asked = append(*c.asked, underlyings...)
	rows = slices.DeleteFunc(rows, func(r store.Candidate) bool { return !slices.Contains(underlyings, r.UnderlyingID) })
	return rows, true, err
}

func TestCompanyPutsMatchCandidates(t *testing.T) {
	t.Parallel()
	// covers: A6
	asked := []int{}
	f := newCandidatesFixture(t, "")
	f.a.deps.optionCandidatesPage = newOptionCandidatesPage
	rd := siteReaders{
		cands: companyShortPut{asked: &asked},
		underlying: fakeCompanyUnderlying{rows: []underlying.Row{{Key: "US:DEMO", Symbol: "DEMO", Market: "US",
			Currency: "USD", Kind: underlying.KindStock, Status: underlying.StatusActive}}},
		ext: map[string]any{siteMarketStateIDsKey: market_state_page.StockIDReader(idsOfSymbols{"DEMO": 7})},
	}
	h := siteHandler(f.a, candidatesClock, "2026-11-05", rd, echoHandler, http.NotFoundHandler())
	get := func(target string) string {
		rec := candidatesGet(t, h, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if candidates := get("/" + siteCandidatesRoute); !strings.Contains(candidates, `"yield":"36.5%"`) {
		t.Fatalf("the candidates page does not show 36.5%%: %.2000s", candidates)
	}
	var doc struct {
		Puts struct {
			Reason string                                             `json:"reason"`
			Rows   []struct{ Contract, Premium, Yield, Below string } `json:"rows"`
			Link   *struct{ Path string }                             `json:"link"`
		} `json:"puts"`
	}
	body := get("/" + siteCompanyRoute + "?c=US:DEMO")
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Puts.Rows) != 1 {
		t.Fatalf("puts %+v: %s", doc.Puts, body)
	}
	row := doc.Puts.Rows[0]
	if row.Yield != "36.5%" || row.Contract != "60 · 11-25" || row.Premium != "$120" {
		t.Errorf("row %+v, want the yield of the candidates page", row)
	}
	if !slices.Equal(slices.Compact(asked), []int{7}) {
		t.Errorf("read the rows of %v, want only the company's", asked)
	}
	if doc.Puts.Link == nil || doc.Puts.Link.Path != "/options/candidates?company=7" {
		t.Errorf("link %+v", doc.Puts.Link)
	}
}
