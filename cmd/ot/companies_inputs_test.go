package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/shared"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute/valuationapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/companies_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// the fixture is the input of the page builder: the stores below hold its rows, the fake compute functions return
// its figures, and the page built through newCompaniesPage must equal the ok fixture in the blocks this builder owns.

type fixtureInput struct {
	Today    string `json:"today"`
	Subjects []struct {
		Issuer    string `json:"issuer"`
		Market    string `json:"market"`
		Symbol    string `json:"symbol"`
		HandPrice string `json:"hand_price"`
	} `json:"subjects"`
	Readings []struct {
		Name, Subject, Day, State string
		Value                     *string
	} `json:"readings"`
	Facts       []contracts.FundamentalFact `json:"facts"`
	Series      []contracts.SeriesPoint     `json:"series"`
	Instruments []struct {
		ID     int64  `json:"id"`
		Symbol string `json:"symbol"`
	} `json:"instruments"`
	OptionRows []struct {
		SessionDay   string `json:"session_day"`
		InstrumentID int    `json:"instrument_id"`
		UnderlyingID int64  `json:"underlying_id"`
		Right        string `json:"right"`
		Expiry       string `json:"expiry"`
		Strike       string `json:"strike"`
	} `json:"option_rows"`
	Quotes []struct {
		SessionDay   string  `json:"session_day"`
		InstrumentID int     `json:"instrument_id"`
		Last         float64 `json:"last"`
	} `json:"quotes"`
	OwnerText map[string]map[string]string `json:"owner_text"`
}

func loadFixtureInput(t *testing.T) fixtureInput {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "contracts", "fixtures", "page.companies_page.v2.input.json"))
	if err != nil {
		t.Fatal(err)
	}
	var in fixtureInput
	if err := json.Unmarshal(b, &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func fixtureDay(t *testing.T, s string) types.SerializableDate {
	t.Helper()
	d, err := time.Parse(dayLayout, s)
	if err != nil {
		t.Fatal(err)
	}
	return types.SerializableDate{Time: d}
}

type fxFakeView struct{ rows []contracts.ReadingRecord }

func (f fxFakeView) WinnerReadings(_ context.Context, name, _, subject string, _, _ contracts.Day) ([]contracts.ReadingRecord, error) {
	var out []contracts.ReadingRecord
	for _, r := range f.rows {
		if r.Name == name && r.Subject == subject {
			out = append(out, r)
		}
	}
	return out, nil
}

func (fxFakeView) Close() error { return nil }

type fxFakeFacts []contracts.FundamentalFact

func (f fxFakeFacts) FactsFiledBy(_ context.Context, source, subject string, _ contracts.Day) ([]contracts.FundamentalFact, error) {
	var out []contracts.FundamentalFact
	for _, x := range f {
		if string(x.Source) == source && x.Subject == subject {
			out = append(out, x)
		}
	}
	return out, nil
}

type fxFakePoints []contracts.SeriesPoint

func (f fxFakePoints) SeriesPoints(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SeriesPoint, error) {
	return f, nil
}

type fxFakeCatalog []int64

func (f fxFakeCatalog) OptionEodLatest(context.Context, contracts.Day) ([]store.OptionEodLatest, error) {
	out := make([]store.OptionEodLatest, 0, len(f))
	for _, id := range f {
		out = append(out, store.OptionEodLatest{UnderlyingID: id})
	}
	return out, nil
}

type fxFakeNames []store.InstrumentName

func (f fxFakeNames) InstrumentNames(_ context.Context, ids []int64) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, n := range f {
		for _, id := range ids {
			if n.InstrumentID == id {
				out = append(out, n)
			}
		}
	}
	return out, nil
}

type fxFakeEod struct{ rows []contracts.OptionEod }

func (f fxFakeEod) OptionEod(_ context.Context, id int64, _, _ contracts.Day) ([]contracts.OptionEod, error) {
	var out []contracts.OptionEod
	for _, r := range f.rows {
		if r.UnderlyingID == int(id) {
			out = append(out, r)
		}
	}
	return out, nil
}

type fxFakeTerms []store.OptionTerms

func (f fxFakeTerms) OptionTerms(_ context.Context, ids []int64) ([]store.OptionTerms, error) {
	var out []store.OptionTerms
	for _, t := range f {
		for _, id := range ids {
			if t.InstrumentID == id {
				out = append(out, t)
			}
		}
	}
	return out, nil
}

// fxFakeBars returns the trades bars built from the quotes of the fixture, one per quote with its last as the close,
// ascending by day; an instrument with no quote gets one bar with the close 10.
type fxFakeBars struct{ quotes []contracts.QuoteSnapshot }

func (f fxFakeBars) PriceBars(_ context.Context, id int64, basis string, from, to contracts.Day) ([]contracts.PriceBar, error) {
	if basis != "trades" || from > to {
		return nil, nil
	}
	var out []contracts.PriceBar
	for _, q := range f.quotes {
		if q.InstrumentID == int(id) && q.Last != nil {
			out = append(out, contracts.PriceBar{SessionDay: q.SessionDay, Close: strconv.FormatFloat(*q.Last, 'f', -1, 64)})
		}
	}
	if len(out) == 0 {
		return []contracts.PriceBar{{SessionDay: fixtureDaySimple("2026-11-09"), Close: "10"}}, nil
	}
	return out, nil
}

// fxFakeStocks answers StockIDs with the listed rows whose name is asked.
type fxFakeStocks []store.InstrumentName

func (f fxFakeStocks) StockIDs(_ context.Context, names []string) ([]store.InstrumentName, error) {
	var out []store.InstrumentName
	for _, n := range f {
		for _, w := range names {
			if n.Name == w {
				out = append(out, n)
			}
		}
	}
	return out, nil
}

type fxFakeOwnerText map[string]map[string]string

func (f fxFakeOwnerText) Moat(_ context.Context, s string) (string, bool, error) {
	t, ok := f["moat"][s]
	return t, ok, nil
}

func (f fxFakeOwnerText) FifthQuestion(_ context.Context, s string) (string, bool, error) {
	t, ok := f["fifth_question"][s]
	return t, ok, nil
}

// fixtureStores builds the fake stores of the fixture.
func fixtureStores(t *testing.T, in fixtureInput) (view fxFakeView, inputs companiesInputs) {
	t.Helper()
	for _, r := range in.Readings {
		rec := contracts.ReadingRecord{Name: r.Name, Subject: r.Subject, Day: fixtureDay(t, r.Day), Value: r.Value}
		if r.State == "ok" {
			rec.State = "ok"
		}
		view.rows = append(view.rows, rec)
	}
	var catalog fxFakeCatalog
	var names fxFakeNames
	for _, i := range in.Instruments {
		catalog = append(catalog, i.ID)
		names = append(names, store.InstrumentName{InstrumentID: i.ID, Type: "stock", Name: i.Symbol})
	}
	var eod fxFakeEod
	var terms fxFakeTerms
	for _, o := range in.OptionRows {
		eod.rows = append(eod.rows, contracts.OptionEod{SessionDay: fixtureDay(t, o.SessionDay), InstrumentID: o.InstrumentID, UnderlyingID: int(o.UnderlyingID)})
		terms = append(terms, store.OptionTerms{InstrumentID: int64(o.InstrumentID), Right: o.Right, Strike: o.Strike, ExpirationDate: contracts.Day(o.Expiry)})
	}
	var quotes []contracts.QuoteSnapshot
	for _, q := range in.Quotes {
		last := q.Last
		quotes = append(quotes, contracts.QuoteSnapshot{SessionDay: fixtureDay(t, q.SessionDay), InstrumentID: q.InstrumentID, Last: &last})
	}
	// the cache row of an instrument is its newest quote, received after the close of 2026-11-10 (market closed, so fresh).
	rows, newest := spotRowsFake{}, map[int]contracts.Day{}
	for _, q := range quotes {
		if d := contracts.Day(q.SessionDay.Format(dayLayout)); d >= newest[q.InstrumentID] {
			newest[q.InstrumentID] = d
			rows[int64(q.InstrumentID)] = contracts.SpotPrice{InstrumentID: q.InstrumentID, Price: *q.Last,
				ReceivedAt: time.Date(2026, 11, 10, 20, 1, 0, 0, time.UTC)}
		}
	}
	inputs = companiesInputs{
		Facts: fxFakeFacts(in.Facts), Series: fxFakePoints(in.Series), Catalog: catalog, Names: names, Eod: eod, Terms: terms,
		Bars: fxFakeBars{quotes: quotes},
	}
	res := &symbolIDs{catalog: catalog, names: names}
	p := newCurrentPrice(res.ID, rows, sessionCal{}, func(context.Context, string) (string, error) { return "XNYS", nil },
		fakeClock{time.Date(2026, 11, 10, 22, 0, 0, 0, time.UTC)})
	inputs.Price = &p
	return view, inputs
}

func fxFourLines(costs []string, stays, earns string) []valuationapi.ReturnLine {
	var lines []valuationapi.ReturnLine
	for _, c := range costs {
		lines = append(lines,
			valuationapi.ReturnLine{Cost: c, Key: valuationapi.LineSpendingStays, State: valuationapi.StateOK, Value: stays},
			valuationapi.ReturnLine{Cost: c, Key: valuationapi.LineSpendingEarns, State: valuationapi.StateOK, Value: earns},
			valuationapi.ReturnLine{Cost: c, Key: valuationapi.LineAnalystPath, State: "left_out", Reason: "no analyst input"},
			valuationapi.ReturnLine{Cost: c, Key: valuationapi.LineSpendingEarnsAnalyst, State: "left_out", Reason: "no analyst input"},
		)
	}
	return lines
}

// fixtureFuncs return the figures of the fixture for SYN1 (US, told by its SEC facts) and SYN2 (JP, EDINET).
func fixtureFuncs() valuationFuncs {
	jp := func(f valuationapi.Filings) bool { return f.Currency == "JPY" }
	dok := func(k, v string) valuationapi.DiagnosisFigure {
		return valuationapi.DiagnosisFigure{Key: k, State: valuationapi.StateOK, Value: v}
	}
	return valuationFuncs{
		StandardOf: func(f []contracts.FundamentalFact) valuationapi.Standard {
			if len(f) > 0 && string(f[0].Source) == "edinet" {
				return valuationapi.JGAAP
			}
			return valuationapi.USGAAP
		},
		BuildFilings: func(_ []contracts.FundamentalFact, _ contracts.Day, s valuationapi.Standard) valuationapi.FilingsResult {
			cur := "USD"
			if s == valuationapi.JGAAP {
				cur = "JPY"
			}
			return valuationapi.FilingsResult{State: valuationapi.StateOK, Filings: valuationapi.Filings{
				Standard: s, Currency: cur, Years: []valuationapi.FilingYear{{FYEnd: "2025-09-30"}},
			}}
		},
		Band: func(id string, f valuationapi.Filings, _ contracts.Day) valuationapi.BandFigure {
			if jp(f) {
				return valuationapi.BandFigure{ID: id, State: valuationapi.StateMissingInput, Reasons: []string{"cyclical"}}
			}
			return valuationapi.BandFigure{ID: id, State: valuationapi.StateOK, Value: "142.50", Low: "114.00", RefHigh: "190.00"}
		},
		ImpliedGrowth: func(f valuationapi.Filings, _ string) valuationapi.ImpliedResult {
			if jp(f) {
				return valuationapi.ImpliedResult{State: valuationapi.StateMissingInput}
			}
			return valuationapi.ImpliedResult{State: valuationapi.StateOK, Primary: "0.041", Rates: []valuationapi.ImpliedRate{
				{Rate: "0.08", Growth: "0.041"}, {Rate: "0.10", Growth: "0.027"}, {Rate: "0.12", Growth: "0.014"},
			}}
		},
		ReturnAtPrice: func(f valuationapi.Filings, costs []string, _ *valuationapi.Analyst, _ contracts.Day) valuationapi.ReturnResult {
			if jp(f) {
				return valuationapi.ReturnResult{State: valuationapi.StateMissingInput, Reasons: []string{"no diluted share count"}}
			}
			return valuationapi.ReturnResult{State: valuationapi.StateOK, Lines: fxFourLines(costs, "0.062", "0.084")}
		},
		Diagnosis: func(f valuationapi.Filings, _ contracts.Day) valuationapi.DiagnosisResult {
			if !jp(f) {
				return valuationapi.DiagnosisResult{}
			}
			return valuationapi.DiagnosisResult{Group: "cyclical", Figures: []valuationapi.DiagnosisFigure{
				dok("operating_margin@2025-03-31", "0.072"), dok("inventory_to_revenue@2025-03-31", "0.18"), dok("revenue@2025-03-31", "1200000"),
				dok("operating_margin@2024-03-31", "0.061"), dok("inventory_to_revenue@2024-03-31", "0.16"), dok("revenue@2024-03-31", "1100000"),
				dok("ranked", "10"), dok("latest_rank", "3"),
				dok("operating_margin_usual_low", "0.06"), dok("operating_margin_usual_high", "0.09"),
				dok("inventory_to_revenue_latest", "0.18"),
			}}
		},
	}
}

// fixtureBase is the part of the Config that entry 24 sets: Read, Subjects, Today and Zone.
func fixtureBase(in fixtureInput, view store.ReadingViewReader) companies_page.Config {
	cfg := companies_page.Config{Today: func() contracts.Day { return contracts.Day(in.Today) }, Read: view, Text: fxFakeOwnerText(in.OwnerText)}
	for _, s := range in.Subjects {
		cfg.Subjects = append(cfg.Subjects, shared.Subject{Issuer: s.Issuer, Market: s.Market, Symbol: s.Symbol, HandPrice: s.HandPrice})
	}
	return cfg
}

func TestPageOverFixtureInputs(t *testing.T) {
	t.Parallel()
	in := loadFixtureInput(t)
	view, inputs := fixtureStores(t, in)
	cfg := newCompaniesPage(fixtureBase(in, view), inputs, fixtureFuncs())
	got, err := companies_page.Build(t.Context(), cfg, time.Date(2026, 11, 10, 14, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var page map[string]json.RawMessage
	if err := json.Unmarshal(got, &page); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "contracts", "fixtures", "page.companies_page.v2.ok.json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]json.RawMessage
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"core"} {
		var w bytes.Buffer
		if err := json.Compact(&w, want[key]); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(page[key], w.Bytes()) {
			t.Errorf("%s differs\n got: %s\nwant: %s", key, page[key], w.Bytes())
		}
	}
}

// priceFor is the current price reader over the symbols of inputs and the cache rows given, in session at 15:00 UTC.
func priceFor(inputs companiesInputs, rows spotRowsFake) *shared.PriceReader {
	res := &symbolIDs{catalog: inputs.Catalog, names: inputs.Names, stocks: inputs.Stocks}
	p := newCurrentPrice(res.ID, rows, sessionCal{}, func(context.Context, string) (string, error) { return "XNYS", nil },
		fakeClock{time.Date(2026, 11, 9, 15, 0, 30, 0, time.UTC)})
	return &p
}

func TestSymbolResolvedViaCatalog(t *testing.T) {
	t.Parallel()
	in := loadFixtureInput(t)
	_, inputs := fixtureStores(t, in)
	// a non-stock instrument of the same name and an id the catalog lists but that has no name do not match first.
	inputs.Catalog = append(inputs.Catalog.(fxFakeCatalog), 900001, 900002)
	inputs.Names = append(inputs.Names.(fxFakeNames), store.InstrumentName{InstrumentID: 900001, Type: "index", Name: "SYN1"})
	inputs.Price = priceFor(inputs, spotRowsFake{800101: {InstrumentID: 800101, Price: 128.4, ReceivedAt: time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC)}})
	cfg := newCompaniesPage(companies_page.Config{}, inputs, valuationFuncs{})
	day := contracts.Day(in.Today)
	spot, ok, err := cfg.Spot(t.Context(), "SYN1", day)
	if err != nil || !ok || spot.Price != "128.4" {
		t.Errorf("spot %+v %v %v", spot, ok, err)
	}
	offers, err := cfg.Offers(t.Context(), "SYN1", day)
	if err != nil || len(offers) != 1 || offers[0] != "120" {
		t.Errorf("offers %v %v", offers, err)
	}
	offers, err = cfg.Offers(t.Context(), "SYN2", day)
	if err != nil || len(offers) != 1 || offers[0] != "2500" {
		t.Errorf("SYN2 offers %v %v", offers, err)
	}
}

func TestUnknownSymbolGivesGap(t *testing.T) {
	t.Parallel()
	in := loadFixtureInput(t)
	_, inputs := fixtureStores(t, in)
	inputs.Price = priceFor(inputs, spotRowsFake{})
	cfg := newCompaniesPage(companies_page.Config{}, inputs, valuationFuncs{})
	spot, ok, err := cfg.Spot(t.Context(), "NOPE", contracts.Day(in.Today))
	if err != nil || ok || spot.Price != "" {
		t.Errorf("spot %+v %v %v", spot, ok, err)
	}
	if offers, err := cfg.Offers(t.Context(), "NOPE", contracts.Day(in.Today)); err != nil || offers != nil {
		t.Errorf("offers %v %v", offers, err)
	}
	// without the catalog readers the page has no Spot and no Offers at all: a gap on every row.
	bare := newCompaniesPage(companies_page.Config{}, companiesInputs{}, valuationFuncs{})
	if bare.Spot != nil || bare.Offers != nil || bare.Facts != nil || bare.Series != nil {
		t.Error("a nil reader set a field")
	}
}

func TestSymbolResolvedViaStockReader(t *testing.T) {
	t.Parallel()
	in := loadFixtureInput(t)
	_, inputs := fixtureStores(t, in)
	// 7203 has no option_eod row: only the stock reader knows it, and the cache row of its id gives the price.
	inputs.Stocks = fxFakeStocks{{InstrumentID: 7203, Type: "stock", Name: "7203"}}
	res := &symbolIDs{catalog: inputs.Catalog, names: inputs.Names, stocks: inputs.Stocks}
	rows := spotRowsFake{7203: {InstrumentID: 7203, Price: 2512.5, ReceivedAt: time.Date(2026, 11, 9, 6, 1, 0, 0, time.UTC)}}
	p := newCurrentPrice(res.ID, rows, sessionCal{}, func(context.Context, string) (string, error) { return "XTKS", nil },
		fakeClock{time.Date(2026, 11, 9, 6, 2, 0, 0, time.UTC)})
	inputs.Price = &p
	cfg := newCompaniesPage(companies_page.Config{}, inputs, valuationFuncs{})
	spot, ok, err := cfg.Spot(t.Context(), "7203", contracts.Day(in.Today))
	if err != nil || !ok || spot.Price != "2512.5" {
		t.Errorf("spot %+v %v %v", spot, ok, err)
	}
}

func TestSharedSymbolStaysAGap(t *testing.T) {
	t.Parallel()
	in := loadFixtureInput(t)
	_, inputs := fixtureStores(t, in)
	inputs.Stocks = fxFakeStocks{
		{InstrumentID: 8001, Type: "stock", Name: "DUP"},
		{InstrumentID: 8002, Type: "stock", Name: "DUP"},
	}
	res := &symbolIDs{catalog: inputs.Catalog, names: inputs.Names, stocks: inputs.Stocks}
	rows := spotRowsFake{8001: {InstrumentID: 8001, Price: 1}, 8002: {InstrumentID: 8002, Price: 2}}
	p := newCurrentPrice(res.ID, rows, sessionCal{}, func(context.Context, string) (string, error) { return "XNYS", nil },
		fakeClock{time.Date(2026, 11, 6, 15, 0, 0, 0, time.UTC)})
	inputs.Price = &p
	cfg := newCompaniesPage(companies_page.Config{}, inputs, valuationFuncs{})
	spot, ok, err := cfg.Spot(t.Context(), "DUP", contracts.Day(in.Today))
	if err != nil || ok || spot.Price != "" {
		t.Errorf("two stock rows must stay a gap: %+v %v %v", spot, ok, err)
	}
}

func fixtureDaySimple(s string) types.SerializableDate {
	d, err := time.Parse(dayLayout, s)
	if err != nil {
		panic(err)
	}
	return types.SerializableDate{Time: d}
}
