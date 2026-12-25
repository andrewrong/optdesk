package main

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// oneShortPut answers one out-of-the-money short put of each day. Its yield at the bid is 1.20/60 x 365/20 = 36.5%;
// the stored yield (of the mid) is another number.
type oneShortPut struct{ marks, strike, bid string }

func (o oneShortPut) Candidates(_ context.Context, day contracts.Day, kind string) ([]store.Candidate, error) {
	if kind != "short_put" {
		return nil, nil
	}
	return []store.Candidate{{
		SessionDay: day, Kind: kind, InstrumentID: 101, Issuer: "DEMO", UnderlyingID: 7, Expiry: "2026-11-25", DTE: 20,
		Right: "put", Strike: cmp.Or(o.strike, "60"), Multiplier: 100, BidEod: cmp.Or(o.bid, "1.20"), Ask: new("1.30"), Spot: new("68"), BuyPrice: new("62"),
		BreakEven: "58.8", AnnualizedYield: new("0.123456"), Delta: new("-0.2"), Iv: new("0.38"), Status: "ok",
		Gates: `[{"gate":"quote","status":"pass","reason":""},{"gate":"events","status":"pass","reason":""}]`, Marks: cmp.Or(o.marks, "[]"),
		EarningsState: "absent", Rank: new(1), RankInUnderlying: new(1),
		ComputedAt: time.Date(2026, 11, 5, 6, 30, 0, 0, time.UTC),
	}}, nil
}

// servedPages are the bodies of the stock page of DEMO and of the candidates page (of query, when given), served over
// the same readers.
func servedPages(t *testing.T, cands store.CandidateReader, query ...string) (stock, candidates string) {
	t.Helper()
	f := newCandidatesFixture(t, "")
	f.a.deps.optionCandidatesPage = newOptionCandidatesPage
	h := siteHandler(f.a, candidatesClock, "2026-11-05", siteReaders{cands: cands}, echoHandler, http.NotFoundHandler())
	get := func(target string) string {
		rec := candidatesGet(t, h, http.MethodGet, target)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", target, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	return get("/" + siteStockRoute + "/DEMO"), get("/" + siteCandidatesRoute + strings.Join(query, ""))
}

type servedStock struct {
	Cards []struct {
		Advice    string `json:"advice"`
		YieldLine string `json:"yield_line"`
	} `json:"cards"`
	Contracts struct {
		Rows []struct {
			Cells []string `json:"cells"`
		} `json:"rows"`
	} `json:"contracts"`
}

func decodeStock(t *testing.T, body string) servedStock {
	t.Helper()
	var p servedStock
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Cards) != 1 || len(p.Contracts.Rows) != 1 {
		t.Fatalf("want one card and one contract row: %s", body)
	}
	return p
}

func TestStockYieldMatchesCandidates(t *testing.T) {
	t.Parallel()
	// covers: A4
	stock, candidates := servedPages(t, oneShortPut{})
	if !strings.Contains(candidates, `"yield":"36.5%"`) {
		t.Fatalf("the candidates page does not show 36.5%%: %.2000s", candidates)
	}
	p := decodeStock(t, stock)
	if got := p.Cards[0].YieldLine; got != "年化 36.5% · 20 天" {
		t.Errorf("card yield line = %q, want the candidates page's 36.5%%", got)
	}
	if got := p.Contracts.Rows[0].Cells[10]; got != "36.5%" {
		t.Errorf("contract table yield = %q, want 36.5%%", got)
	}
}

// The one exception to the same yield on both pages, in the words of the requirement: 价内合约的年化不显示，写“价内，不计”.
// The candidates page still writes the time-value yield of the put in its grey line.
func TestStockYieldMatchesCandidatesExceptInTheMoney(t *testing.T) {
	t.Parallel()
	// Strike 70 over the price of 68: the time value is 3.20 - 2 = 1.20.
	stock, candidates := servedPages(t, oneShortPut{strike: "70", bid: "3.20"}, "?company=7")
	if !strings.Contains(candidates, "年化 31.3%") {
		t.Fatalf("the candidates page does not show 年化 31.3%%: %s", candidates)
	}
	p := decodeStock(t, stock)
	if got := p.Cards[0].YieldLine; got != "价内，不计 · 20 天" {
		t.Errorf("card yield line = %q, want 价内，不计", got)
	}
	if got := p.Contracts.Rows[0].Cells[10]; got != "价内，不计" {
		t.Errorf("contract table yield = %q, want 价内，不计", got)
	}
	if got := p.Cards[0].Advice; got != "不建议卖出：行权价高于现价（价内）" {
		t.Errorf("advice = %q", got)
	}
}

func TestStockPageWiredWithTiers(t *testing.T) {
	t.Parallel()
	// covers: A6
	stock, _ := servedPages(t, oneShortPut{})
	if got := decodeStock(t, stock).Cards[0].Advice; !strings.HasPrefix(got, "建议：卖出 1 张 put") {
		t.Errorf("advice of a fits contract = %q, want the sale advice", got)
	}
}

// The candidates page lists a fits row with the wide-spread mark apart, to be sold only with a limit price.
func TestStockPageWideSpreadRowIsToCheck(t *testing.T) {
	t.Parallel()
	// covers: A2
	stock, _ := servedPages(t, oneShortPut{marks: `["wide_spread_limit"]`})
	if got := decodeStock(t, stock).Cards[0].Advice; got != "待查：价差宽·需挂单" {
		t.Errorf("advice of a wide-spread contract = %q", got)
	}
}
