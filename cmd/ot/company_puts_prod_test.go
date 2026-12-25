package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidatecur"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// prodOldStore has the reads of the production old candidate store (candidate.Store). runs holds, by currency and
// day, all the rows of the newest run of that day; a day that is absent had no run.
type prodOldStore struct {
	runs  map[string]map[contracts.Day][]store.Candidate
	whole int // reads of a day's whole table
}

func (s *prodOldStore) of(currency string, day contracts.Day, underlyings []int) []store.Candidate {
	return slices.DeleteFunc(slices.Clone(s.runs[currency][day]),
		func(r store.Candidate) bool { return !slices.Contains(underlyings, r.UnderlyingID) })
}

func (s *prodOldStore) Candidates(_ context.Context, day contracts.Day, _ string) ([]store.Candidate, error) {
	s.whole++
	return s.runs["USD"][day], nil
}

func (s *prodOldStore) CandidatesIn(_ context.Context, day contracts.Day, _, currency string) ([]candidatecur.Row, error) {
	s.whole++
	out := []candidatecur.Row{}
	for _, r := range s.runs[currency][day] {
		out = append(out, candidatecur.Row{Candidate: r, Currency: currency})
	}
	return out, nil
}

func (s *prodOldStore) CompanyCandidates(_ context.Context, day contracts.Day, _, currency string,
	underlyings []int) ([]store.Candidate, bool, error) {
	_, ran := s.runs[currency][day]
	return s.of(currency, day, underlyings), ran, nil
}

// CandidatesRange reads the USD rows only, as candidate.Store does.
func (s *prodOldStore) CandidatesRange(_ context.Context, from, to contracts.Day, _ []string,
	underlyings []int) ([]store.Candidate, error) {
	var out []store.Candidate
	for day := range s.runs["USD"] {
		if day >= from && day <= to {
			out = append(out, s.of("USD", day, underlyings)...)
		}
	}
	return out, nil
}

func (s *prodOldStore) UnderlyingIDs(context.Context, []string) ([]store.InstrumentName, error) {
	return nil, nil
}

func (s *prodOldStore) Close() error { return nil }

// wired is old behind the wrapper production opens (openResultCandidateStore).
func wired(t *testing.T, old *prodOldStore) candidateStore {
	t.Helper()
	cands, err := openResultCandidateWith(
		func(context.Context, string) (resultStore, error) { return &rangeResultStore{}, nil },
		func(context.Context, string) (candidateStore, error) { return old, nil })(t.Context(), "dsn")
	if err != nil {
		t.Fatal(err)
	}
	return cands
}

// shortPutOf is the short put of oneShortPut on day, of the underlying id.
func shortPutOf(t *testing.T, day contracts.Day, id int) store.Candidate {
	t.Helper()
	rows, err := oneShortPut{}.Candidates(t.Context(), day, "short_put")
	if err != nil {
		t.Fatal(err)
	}
	rows[0].UnderlyingID = id
	return rows[0]
}

type companyPutsDoc struct {
	Puts struct {
		Reason string                                             `json:"reason"`
		Rows   []struct{ Contract, Premium, Yield, Below string } `json:"rows"`
		Link   *struct{ Path string }                             `json:"link"`
	} `json:"puts"`
}

// servedCompanyPuts is the puts block of the company page of one company, served over cands, and the log.
func servedCompanyPuts(t *testing.T, cands store.CandidateReader, market, currency, symbol string,
	id int64) (companyPutsDoc, string) {
	t.Helper()
	var logs bytes.Buffer
	f := newCandidatesFixture(t, "")
	f.a.log = slog.New(slog.NewTextHandler(&logs, nil))
	f.a.deps.optionCandidatesPage = newOptionCandidatesPage
	key := market + ":" + symbol
	rd := siteReaders{
		cands: cands,
		underlying: fakeCompanyUnderlying{rows: []underlying.Row{{Key: key, Symbol: symbol, Market: market,
			Currency: currency, Kind: underlying.KindStock, Status: underlying.StatusActive}}},
		ext: map[string]any{siteMarketStateIDsKey: market_state_page.StockIDReader(idsOfSymbols{symbol: id})},
	}
	h := siteHandler(f.a, candidatesClock, "2026-11-05", rd, echoHandler, http.NotFoundHandler())
	rec := candidatesGet(t, h, http.MethodGet, "/"+siteCompanyRoute+"?c="+key)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var doc companyPutsDoc
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	return doc, logs.String()
}

// covers: A4
func TestCompanyPutsMissingWiringWarns(t *testing.T) {
	t.Parallel()
	// A store without the company reads is not wired.
	doc, logs := servedCompanyPuts(t, demoCandidates{}, "US", "USD", "DEMO", 7)
	if !strings.Contains(doc.Puts.Reason, "没有接上") {
		t.Errorf("reason %q", doc.Puts.Reason)
	}
	if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "company puts not wired") {
		t.Errorf("no warning in the log: %q", logs)
	}
}

// covers: A1
func TestCompanyPutsUseProductionCandidateStore(t *testing.T) {
	t.Parallel()
	const day = "2026-11-05"
	old := &prodOldStore{runs: map[string]map[contracts.Day][]store.Candidate{
		"USD": {day: {shortPutOf(t, day, 7), shortPutOf(t, day, 9)}},
	}}
	doc, logs := servedCompanyPuts(t, wired(t, old), "US", "USD", "DEMO", 7)
	if len(doc.Puts.Rows) != 1 {
		t.Fatalf("puts %+v", doc.Puts)
	}
	if row := doc.Puts.Rows[0]; row.Yield != "36.5%" || row.Contract != "60 · 11-25" || row.Premium != "$120" {
		t.Errorf("row %+v, want the yield of the candidates page", row)
	}
	if doc.Puts.Link == nil || doc.Puts.Link.Path != "/options/candidates?company=7" {
		t.Errorf("link %+v", doc.Puts.Link)
	}
	if old.whole != 0 {
		t.Errorf("%d reads of a whole day, want the company's rows only", old.whole)
	}
	if strings.Contains(logs, "company puts not wired") {
		t.Errorf("log %q", logs)
	}
}

// covers: A3
func TestCompanyPutsRanButNone(t *testing.T) {
	t.Parallel()
	const day, before = "2026-11-05", "2026-11-04"
	blocked := shortPutOf(t, day, 7)
	blocked.Status, blocked.Gates = "blocked", `[{"gate":"quote","status":"fail","reason":"no_quote"}]`
	for name, tc := range map[string]struct {
		runs   map[contracts.Day][]store.Candidate
		reason string
	}{
		"none of the company's fits": {map[contracts.Day][]store.Candidate{day: {blocked}}, "没有适合的合约"},
		// The newest run has no row of the company: the fit of the day before is not offered again.
		"the run has no row of the company": {map[contracts.Day][]store.Candidate{
			day: {shortPutOf(t, day, 9)}, before: {shortPutOf(t, before, 7)}}, "没有候选"},
		"no run at all": {nil, "没有候选"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			old := &prodOldStore{runs: map[string]map[contracts.Day][]store.Candidate{"USD": tc.runs}}
			doc, _ := servedCompanyPuts(t, wired(t, old), "US", "USD", "DEMO", 7)
			if !strings.Contains(doc.Puts.Reason, tc.reason) || len(doc.Puts.Rows) != 0 {
				t.Errorf("reason %q rows %+v, want %q", doc.Puts.Reason, doc.Puts.Rows, tc.reason)
			}
		})
	}
}

// covers: A2
func TestCompanyPutsJapaneseCandidates(t *testing.T) {
	t.Parallel()
	const day = "2026-11-05"
	yen := shortPutOf(t, day, 2411)
	yen.Strike, yen.BidEod, yen.Spot, yen.BuyPrice, yen.BreakEven = "4500", "90", new("5044"), new("4600"), "4410"
	yen.Ask = new("95")
	other := yen
	other.UnderlyingID = 2407
	old := &prodOldStore{runs: map[string]map[contracts.Day][]store.Candidate{"JPY": {day: {yen, other}}}}
	doc, _ := servedCompanyPuts(t, wired(t, old), "JP", "JPY", "8058", 2411)
	if len(doc.Puts.Rows) != 1 {
		t.Fatalf("puts %+v", doc.Puts)
	}
	if row := doc.Puts.Rows[0]; row.Contract != "4,500 · 11-25" && row.Contract != "4500 · 11-25" {
		t.Errorf("row %+v", row)
	}
	if row := doc.Puts.Rows[0]; !strings.HasPrefix(row.Premium, "¥") {
		t.Errorf("premium %q, want yen", row.Premium)
	}
	if old.whole != 0 {
		t.Errorf("%d reads of a whole day, want the company's rows only", old.whole)
	}
}
