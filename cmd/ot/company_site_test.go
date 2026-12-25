package main

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

// companyReads records what each reader of the company page was asked for.
type companyReads struct {
	mu   sync.Mutex
	seen []string
}

func (r *companyReads) add(what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, what)
}

type companyPageFacts struct{ reads *companyReads }

func (f companyPageFacts) FactsFiledBy(ctx context.Context, s, subj string, c contracts.Day) ([]contracts.FundamentalFact, error) {
	return f.FactsWithPeriodFiledBy(ctx, s, subj, c)
}

func (f companyPageFacts) FactsWithPeriodFiledBy(_ context.Context, _, subj string, _ contracts.Day) ([]contracts.FundamentalFact, error) {
	f.reads.add("facts " + subj)
	return []contracts.FundamentalFact{
		agreeFact("10-Q", "q1", "2026-05-01", "2026-01-01", "2026-03-31", "100", "Q1"),
		agreeFact("10-Q", "q2", "2026-08-01", "2026-04-01", "2026-06-30", "250", "Q2"),
	}, nil
}

func (f companyPageFacts) LatestQuarterFiled(_ context.Context, _ string, subjects []string, _ contracts.Day) (map[string]contracts.Day, error) {
	f.reads.add("filings " + strings.Join(subjects, ","))
	return map[string]contracts.Day{}, nil
}

type companyPageBars struct{ reads *companyReads }

func (b companyPageBars) PriceBars(_ context.Context, id int64, _ string, _, _ contracts.Day) ([]contracts.PriceBar, error) {
	b.reads.add("bars " + strconv.FormatInt(id, 10))
	day := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	return []contracts.PriceBar{{SessionDay: types.SerializableDate{Time: day}, Close: "141.83", Currency: "USD"}}, nil
}

type companyPageEarnings struct{ reads *companyReads }

func (e companyPageEarnings) EarningsDates(_ context.Context, issuer string, _, _ contracts.Day) ([]contracts.EarningsDate, error) {
	e.reads.add("earnings " + issuer)
	return nil, nil
}

type companyPageValuation struct{ valuation.Reader }

func (companyPageValuation) Current(context.Context) (valuation.State, error) {
	entry := func(key, symbol string) valuation.Entry {
		return valuation.Entry{
			Profile: valuation.Profile{CompanyKey: key, Symbol: symbol, Currency: "USD", RMarket: "US"},
			Current: &valuation.Review{CompanyKey: key, VersionDate: "2026-11-01", Status: "effective", V: "178", P: "3"},
		}
	}
	return valuation.State{
		Entries:  []valuation.Entry{entry("US:AAPL", "AAPL"), entry("US:NVDA", "NVDA")},
		RVersion: &valuation.RVersion{RUS: "0.85", RJP: "1", RHKCN: "1"},
		Margin: &valuation.MarginTableVersion{Rows: []valuation.MarginTableRow{
			{PFrom: "1", M: "0.25", W: "0.12", H: "0.40", S: "0.25"},
		}},
	}, nil
}

func companyPageReaders(reads *companyReads) siteReaders {
	row := func(symbol, name, issuer string) underlying.Row {
		return underlying.Row{Key: "US:" + symbol, Symbol: symbol, Name: name, Market: "US", Currency: "USD",
			Kind: underlying.KindStock, Status: underlying.StatusActive, Issuer: issuer}
	}
	return siteReaders{
		underlying: fakeCompanyUnderlying{rows: []underlying.Row{
			row("AAPL", "Apple", "cik:0000320193"), row("NVDA", "英伟达", "cik:0001045810"),
		}},
		bars: companyPageBars{reads}, earnings: companyPageEarnings{reads},
		ext: map[string]any{
			siteFactsKey:          store.FactReader(companyPageFacts{reads}),
			siteMarketStateIDsKey: market_state_page.StockIDReader(idsOfSymbols{"AAPL": 11, "NVDA": 22}),
			siteValuationKey:      valuation.Reader(companyPageValuation{}),
		},
	}
}

func TestCompanyRouteServes(t *testing.T) {
	// covers: A1
	t.Parallel()
	rd := companyPageReaders(&companyReads{})
	code, body := companySiteGet(t, rd, http.MethodGet, "/company?c=US:NVDA")
	if code != http.StatusOK || !strings.Contains(body, `"schema":"company_page","schema_version":1`) {
		t.Fatalf("GET: %d %s", code, body)
	}
	at := -1
	for _, block := range []string{"header", "summary", "health", "price", "cash", "quarters", "sources"} {
		next := strings.Index(body, `"`+block+`":{`)
		if next <= at {
			t.Fatalf("block %s is missing or out of order: %s", block, body)
		}
		at = next
	}
	var doc struct {
		Header struct {
			Title     string `json:"title"`
			PriceText string `json:"price_text"`
		} `json:"header"`
		Summary struct {
			Sentence string `json:"sentence"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Header.Title != "英伟达 NVDA" || doc.Header.PriceText != "收盘 141.83 美元，11 月 5 日" {
		t.Errorf("header %+v", doc.Header)
	}
	if !strings.HasPrefix(doc.Summary.Sentence, "价格合理") {
		t.Errorf("sentence %q", doc.Summary.Sentence)
	}
}

func TestCompanyReadsOneCompany(t *testing.T) {
	// covers: A7
	t.Parallel()
	reads := &companyReads{}
	code, body := companySiteGet(t, companyPageReaders(reads), http.MethodGet, "/company?c=US:NVDA")
	if code != http.StatusOK || !strings.Contains(body, `"company":{"key":"US:NVDA"`) {
		t.Fatalf("%d %s", code, body)
	}
	slices.Sort(reads.seen)
	got := slices.Compact(reads.seen)
	want := []string{"bars 22", "earnings cik:0001045810", "facts cik:0001045810", "filings cik:0001045810"}
	if !slices.Equal(got, want) {
		t.Fatalf("read %v, want %v", got, want)
	}
}
