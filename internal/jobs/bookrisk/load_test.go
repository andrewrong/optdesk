package bookrisk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/mark"
	"github.com/andrewrong/optdesk/internal/strategy"
)

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }

func (w *world) loadAlias(t *testing.T, alias string) loaded {
	t.Helper()
	l, err := w.newJob(t).load(context.Background(), alias, runDay)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestBookRiskNewIndexClassLegIsCashSettledWithEmptyTerms(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.addPut("mine", "SPX", "USD")
	w.addPut("mine", "AAA", "USD")
	got := map[string]bool{}
	for _, h := range w.loadAlias(t, "mine").book.Holdings {
		got[h.Underlying] = h.Option.CashSettled
		if h.Underlying == "SPX" && h.Class != "broad_high" {
			t.Fatalf("SPX class = %q", h.Class)
		}
	}
	if !got["SPX"] || got["AAA"] {
		t.Fatalf("cash settled = %v", got)
	}
}

func TestBookRiskNewCashSettledFromTermsFields(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		style, settle string
		want          bool
	}{{"european", "cash", true}, {"European", "Cash", true}, {"american", "physical", false},
		{"european", "physical", false}, {"unknown", "unknown", false}, {"", "", false}} {
		w := newWorld()
		w.addPut("mine", "AAA", "USD")
		w.capture["mine"] = append(w.capture["mine"], store.Position{Symbol: "AAA", SecType: "STOCK", Currency: "USD", ConID: 5, Quantity: "100"})
		w.eod[5] = []contracts.OptionEod{{InstrumentID: 9, SessionDay: date("2026-11-06"), Bid: new(float64(1)),
			Ask: new(float64(2)), UnderlyingPrice: new(float64(55))}}
		w.terms = []store.OptionTerms{{InstrumentID: 9, Right: "put", Strike: "50", ExpirationDate: "2026-12-18",
			ExerciseStyle: c.style, SettlementType: c.settle}}
		var opt *bool
		for _, h := range w.loadAlias(t, "mine").book.Holdings {
			if h.Option != nil {
				v := h.Option.CashSettled
				opt = &v
			}
		}
		if opt == nil || *opt != c.want {
			t.Fatalf("%s/%s: cash settled = %v, want %v", c.style, c.settle, opt, c.want)
		}
	}
}

func TestBookRiskNewCaptureOnlyPositionIsNotInLedger(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.aliases = []string{"mine"}
	w.addPut("mine", "AAA", "USD")
	w.capture["mine"] = append(w.capture["mine"], store.Position{Symbol: "ZZZ", SecType: "OPTION", Right: "call", Strike: "10",
		Expiry: "2026-12-18", Quantity: "-1", Currency: "USD"})
	l := w.loadAlias(t, "mine")
	if len(l.notInLedger) != 1 || l.notInLedger[0].Underlying != "ZZZ" || l.notInLedger[0].Reason != "not_in_ledger" ||
		l.notInLedger[0].Currency != "USD" {
		t.Fatalf("notInLedger = %+v", l.notInLedger)
	}
	w.totals["mine"] = map[string]string{"USD": "100.00"}
	rows := w.run(t)
	r := rows["book_risk/mine:USD"]
	f := factsOf(t, r)
	if r.Status != "unknown" || !strings.Contains(f["excluded"], "not_in_ledger") {
		t.Fatalf("row = %s %v", r.Status, f)
	}
	if _, has := f["worst_loss_USD"]; has {
		t.Fatal("a currency with a capture-only position keeps its total")
	}
}

func TestBookRiskNewSharePriceFromQuoteElseMark(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.addPut("mine", "AAA", "USD")
	w.capture["mine"] = append(w.capture["mine"],
		store.Position{Symbol: "AAA", SecType: "STOCK", Currency: "USD", ConID: 5, Quantity: "100"},
		store.Position{Symbol: "BBB", SecType: "STOCK", Currency: "USD", ConID: 6, Quantity: "10"},
		store.Position{Symbol: "CCC", SecType: "STOCK", Currency: "USD", ConID: 7, Quantity: "10"})
	w.eod[5] = []contracts.OptionEod{{InstrumentID: 9, SessionDay: date("2026-11-06"), Bid: new(float64(1)), Ask: new(float64(2)), UnderlyingPrice: new(55.5)}}
	w.terms = []store.OptionTerms{{InstrumentID: 9, Right: "put", Strike: "50", ExpirationDate: "2026-12-18"}}
	w.marks["mine"] = []mark.PositionMark{{ConID: 5, Price: "1", Status: "ok", Basis: "mid", SessionDay: "2026-11-06"},
		{ConID: 6, Price: "20.25", Status: "ok", Basis: "mid", SessionDay: "2026-11-06"},
		{ConID: 7, Price: "", Status: "ok", Basis: "none", SessionDay: "2026-11-06"}}
	spots := map[string]string{}
	usable := map[string]bool{}
	for _, h := range w.loadAlias(t, "mine").book.Holdings {
		if h.Option == nil {
			spots[h.Underlying], usable[h.Underlying] = h.Spot, h.MarkUsable
		}
	}
	if spots["AAA"] != "55.5" || spots["BBB"] != "20.25" || spots["CCC"] != "" || !usable["AAA"] || !usable["BBB"] || usable["CCC"] {
		t.Fatalf("spots %v usable %v", spots, usable)
	}
}

func TestBookRiskNewAliasWithNothingHasNoBook(t *testing.T) {
	t.Parallel()
	w := newWorld()
	l := w.loadAlias(t, "mine")
	if !l.empty {
		t.Fatal("an alias with no ledger row and no capture has a book")
	}
	if rows := w.run(t); len(rows) != 0 || len(w.inserted) != 0 {
		t.Fatalf("rows written for an empty book: %v", keysOf(rows))
	}
}

// pageSequence is a copy of the sequence of internal/pages/risk_page/load.go (ledger rows, Replay, capture of
// OPTION and STOCK rows, quotes through the option terms) followed by Evaluate; the page package is not imported.
func pageSequence(t *testing.T, w *world, alias string) []compute.StructureLeg {
	t.Helper()
	ctx := context.Background()
	rows, _ := ledgerFake{w}.FlexTradeRows(ctx, alias)
	var trades []compute.LedgerTrade
	for _, r := range rows {
		trades = append(trades, compute.LedgerTrade{TransactionID: r.TransactionID, Revision: r.Revision, Attributes: map[string]string{}})
	}
	days := []contracts.Day{"2026-11-05", "2026-11-06", "2026-11-09"}
	res := replayFake{w}.Replay(compute.LedgerInput{Alias: alias, Trades: trades, SessionDays: days, AsOf: runDay}, compute.LedgerParams{})
	in := compute.StructureInput{Alias: alias, AsOf: runDay, SessionDays: days, Positions: res.Positions, Cycles: res.Cycles, HeldDay: "2026-11-06"}
	conIDs := map[string]int64{}
	for _, p := range w.capture[alias] {
		switch p.SecType {
		case "OPTION":
			in.Held = append(in.Held, compute.HeldOption{Underlying: p.Symbol, Right: strings.ToUpper(p.Right[:1]),
				Strike: p.Strike, Expiry: p.Expiry, Quantity: p.Quantity})
		case "STOCK":
			conIDs[p.Symbol] = p.ConID
		}
	}
	for _, p := range in.Positions {
		for _, e := range w.eod[conIDs[p.Underlying]] {
			for _, tm := range w.terms {
				if int(tm.InstrumentID) == e.InstrumentID {
					in.Quotes = append(in.Quotes, quoteOf(p.Underlying, tm, e))
				}
			}
		}
	}
	var legs []compute.StructureLeg
	for _, s := range (structFake{}).Evaluate(in, compute.StructureParams{}).Structures {
		legs = append(legs, s.Legs...)
	}
	return legs
}

func TestBookRiskNewLegsEqualRiskPageStructureLegs(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.addPut("mine", "AAA", "USD")
	w.addPut("mine", "BBB", "USD")
	w.capture["mine"] = append(w.capture["mine"], store.Position{Symbol: "AAA", SecType: "STOCK", Currency: "USD", ConID: 5, Quantity: "100"})
	w.eod[5] = []contracts.OptionEod{{InstrumentID: 9, SessionDay: date("2026-11-06"), Bid: new(float64(1)),
		Ask: new(float64(2)), UnderlyingPrice: new(float64(55))}}
	w.terms = []store.OptionTerms{{InstrumentID: 9, Right: "put", Strike: "50", ExpirationDate: "2026-12-18"}}
	want := pageSequence(t, w, "mine")
	var got []compute.StructureLeg
	for _, h := range w.loadAlias(t, "mine").book.Holdings {
		if h.Option != nil {
			got = append(got, compute.StructureLeg{Right: h.Option.Right, Strike: h.Option.Strike, Expiry: h.Option.Expiry,
				Quantity: h.Quantity, Multiplier: h.Multiplier, Mid: h.Mark})
		}
	}
	if len(want) != 2 || len(got) != len(want) {
		t.Fatalf("legs: got %d want %d", len(got), len(want))
	}
	for i := range want {
		w := want[i]
		w.PositionID, w.OpenPrice, w.MarkStatus, w.LegPnL = "", "", "", ""
		if got[i] != w {
			t.Fatalf("leg %d: got %+v want %+v", i, got[i], w)
		}
	}
	if want[0].Mid != "1.5" && want[1].Mid != "1.5" {
		t.Fatalf("the fake world gives no mark: %+v", want)
	}
}

// fileSeries reads the points of a series from a JSON file the test wrote.
type fileSeries struct{ path string }

func (f fileSeries) SeriesPoints(_ context.Context, id string, _, _ contracts.Day) ([]contracts.SeriesPoint, error) {
	b, err := os.ReadFile(f.path)
	if err != nil {
		return nil, err
	}
	var pts map[string][]float64 // date -> [value]
	if err := json.Unmarshal(b, &pts); err != nil || id != "DGS3MO" {
		return nil, err
	}
	var out []contracts.SeriesPoint
	for d, v := range pts {
		x := v[0]
		out = append(out, contracts.SeriesPoint{ObservationDate: date(d), Value: &x})
	}
	return out, nil
}

func TestBookRiskNewRateIsTheNewestSeriesPoint(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "series.json")
	if err := os.WriteFile(path, []byte(`{"2026-11-05":[4.5],"2026-11-06":[4.25],"2026-11-03":[4.1]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w := newWorld()
	w.addPut("mine", "AAA", "USD")
	st := w.stores()
	st.Series = fileSeries{path}
	j, err := New(st, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	l, err := j.(*job).load(context.Background(), "mine", runDay)
	if err != nil {
		t.Fatal(err)
	}
	if l.book.Rate != "0.0425" {
		t.Fatalf("rate = %q", l.book.Rate)
	}
}

func TestBookRiskQuotesUseStockInstrumentID(t *testing.T) {
	t.Parallel()
	w := newWorld()
	w.addPut("mine", "AAA", "USD")
	w.capture["mine"] = append(w.capture["mine"], store.Position{Symbol: "AAA", SecType: "STOCK", Currency: "USD", ConID: 5, Quantity: "100"})
	w.stockIDs = map[string]int64{"AAA": 77}
	w.eod[77] = []contracts.OptionEod{{InstrumentID: 9, SessionDay: date("2026-11-06"), Bid: new(float64(1)),
		Ask: new(float64(2)), UnderlyingPrice: new(float64(55))}}
	w.terms = []store.OptionTerms{{InstrumentID: 9, Right: "put", Strike: "50", ExpirationDate: "2026-12-18"}}
	j := w.newJob(t)
	qs, _, err := j.quotes(context.Background(), w.positions["mine"], "2026-11-06")
	if err != nil || len(qs) != 1 || qs[0].Underlying != "AAA" {
		t.Fatalf("quotes = %+v, %v", qs, err)
	}
	j.st.StockIDs = nil
	if qs, _, err := j.quotes(context.Background(), w.positions["mine"], "2026-11-06"); err != nil || len(qs) != 0 {
		t.Fatalf("nil StockIDs: quotes = %+v, %v", qs, err)
	}
}

// marksByDay answers the marks of the world by session day: a day not in the map has none.
type marksByDay struct {
	days map[string][]mark.PositionMark
}

func (m marksByDay) Marks(_ context.Context, _, day string) ([]mark.PositionMark, error) {
	return m.days[day], nil
}

func (w *world) stockHolding(t *testing.T, st Stores, symbol string) strategy.RiskHolding {
	t.Helper()
	j, err := New(st, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	l, err := j.(*job).load(context.Background(), "mine", runDay)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range l.book.Holdings {
		if h.Option == nil && h.Underlying == symbol {
			return h
		}
	}
	t.Fatalf("no share holding %s", symbol)
	return strategy.RiskHolding{}
}

func TestBookRiskNewShareWithoutQuoteUsesUnexpiredCloseAndRecordsItsDay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		days      map[string][]mark.PositionMark
		wantSpot  string
		wantDay   contracts.Day
		wantUsage bool
	}{
		{"close of an earlier day", map[string][]mark.PositionMark{
			"2026-11-05": {{ConID: 6, Price: "", Close: "21.5", Status: "ok", Basis: "none", SessionDay: "2026-11-05"}}},
			"21.5", "2026-11-05", true},
		{"today's mark wins over an older one", map[string][]mark.PositionMark{
			"2026-11-06": {{ConID: 6, Price: "30", Status: "ok", Basis: "mid", SessionDay: "2026-11-06"}},
			"2026-11-05": {{ConID: 6, Price: "21.5", Status: "ok", Basis: "mid", SessionDay: "2026-11-05"}}},
			"30", "2026-11-06", true},
		{"a price older than the limit is no price", map[string][]mark.PositionMark{
			"2026-10-20": {{ConID: 6, Price: "21.5", Status: "ok", Basis: "mid", SessionDay: "2026-10-20"}}},
			"", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld()
			w.addPut("mine", "AAA", "USD")
			w.capture["mine"] = append(w.capture["mine"],
				store.Position{Symbol: "BBB", SecType: "STOCK", Currency: "USD", ConID: 6, Quantity: "10"})
			st := w.stores()
			st.Marks = marksByDay{tc.days}
			h := w.stockHolding(t, st, "BBB")
			if h.Spot != tc.wantSpot || h.SpotDay != tc.wantDay || h.MarkDay != tc.wantDay || h.MarkUsable != tc.wantUsage {
				t.Fatalf("holding %+v", h)
			}
		})
	}
}
