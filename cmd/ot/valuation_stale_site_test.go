package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

// filingFacts is the fact store of the site with the batch read of filing days; it keeps the subjects of each call.
type filingFacts struct {
	emptyCompanyFacts
	calls [][]string
}

func (f *filingFacts) LatestQuarterFiled(_ context.Context, _ string, subjects []string, _ contracts.Day) (map[string]contracts.Day, error) {
	f.calls = append(f.calls, subjects)
	return map[string]contracts.Day{"cik:0000000001": "2026-11-20"}, nil
}

// covers: A5
func TestValuationWiredWithFilingDates(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, underlyingsEnv)
	f := newFakeValuation()
	for _, key := range []string{"US:AAA", "US:BBB"} {
		f.profiles = append(f.profiles, valuation.Profile{CompanyKey: key, Name: key, Symbol: key[3:], Currency: "USD", RMarket: "US", Pool: "in_pool"})
		f.reviews = append(f.reviews, valuation.Review{ReviewID: "r-" + key, CompanyKey: key, Type: "first",
			VersionDate: "2026-11-01", Status: "effective", Source: "owner", V: "100", P: "3"})
	}
	rows := []underlying.Row{
		{Key: "US:AAA", Symbol: "AAA", Market: "US", Currency: "USD", Issuer: "cik:0000000001"},
		{Key: "US:BBB", Symbol: "BBB", Market: "US", Currency: "USD", Issuer: "cik:0000000002"},
	}
	facts := &filingFacts{}
	rd := siteReaders{
		underlying: &fakeUnderlyingStore{rows: rows}, series: onePoint{},
		ext: map[string]any{siteValuationKey: valuation.Reader(f), siteFactsKey: store.FactReader(facts)},
	}
	h := siteHandler(a, fakeClock{postNow}, "", rd, echoHandler, http.NotFoundHandler())
	rec := settingsGet(t, h, http.MethodGet, "/valuation")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %.200q", rec.Code, rec.Body)
	}
	if len(facts.calls) != 1 || len(facts.calls[0]) != 2 {
		t.Errorf("filing reads = %v, want one read of both companies", facts.calls)
	}
	var doc struct {
		Rows []struct {
			Key  string `json:"company_key"`
			Note string `json:"stale_note"`
		} `json:"rows"`
		Count int `json:"stale_count"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	validateValuationDoc(t, rec.Body.Bytes(), "page.valuation_page.v1.json")
	notes := map[string]string{}
	for _, r := range doc.Rows {
		notes[r.Key] = r.Note
	}
	if doc.Count != 1 || notes["US:AAA"] != "11-20 财报后未复核" || notes["US:BBB"] != "无法判断是否过期" {
		t.Errorf("count %d, notes %v", doc.Count, notes)
	}
}
