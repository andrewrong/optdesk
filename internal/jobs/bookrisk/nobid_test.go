package bookrisk

import (
	"context"
	"strconv"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
	"github.com/andrewrong/optdesk/internal/strategy/risk/bsm"
	"github.com/andrewrong/optdesk/internal/strategy/risk/stress"
)

// quoteRow is the captured quote of one contract.
func quoteRow(t *testing.T, under, strike, expiry string) map[string]string {
	t.Helper()
	for _, r := range sampleRows(t, "testdata/option_eod_2026-12-24.txt") {
		if r["trading_class"] == under && r["strike"] == strike && r["expiry"] == expiry {
			return r
		}
	}
	t.Fatalf("no sample row %s %s %s", under, strike, expiry)
	return nil
}

// heldQuote is one position and the newest stored quote of its contract.
type heldQuote struct {
	row      map[string]string
	quantity string
}

// runQuotes runs the job on the captured day with the real stresser over one account holding the given contracts,
// and returns the account's row.
func runQuotes(t *testing.T, held ...heldQuote) strategyresult.Row {
	t.Helper()
	w := newWorld()
	w.ledger["mine"] = []store.FlexTradeRow{{TransactionID: "t1", Revision: 1, Attributes: `{}`}}
	w.stockIDs = map[string]int64{}
	for i, h := range held {
		r, id := h.row, int64(100+i)
		under := r["trading_class"]
		if _, ok := w.stockIDs[under]; !ok {
			w.stockIDs[under] = int64(1 + i)
		}
		w.positions["mine"] = append(w.positions["mine"], compute.LedgerPosition{PositionID: strconv.Itoa(i), Alias: "mine",
			Underlying: under, Status: "open", Right: r["right"], Expiry: r["expiry"], Strike: r["strike"],
			Quantity: h.quantity, Multiplier: r["multiplier"], Currency: "USD"})
		w.capture["mine"] = append(w.capture["mine"], store.Position{Symbol: under, SecType: "OPTION", Currency: "USD",
			Right: r["right"], Strike: r["strike"], Expiry: r["expiry"], Quantity: h.quantity})
		w.eod[w.stockIDs[under]] = append(w.eod[w.stockIDs[under]], contracts.OptionEod{InstrumentID: int(id),
			SessionDay: date(r["session_day"]), Bid: number(t, r["bid"]), Ask: number(t, r["ask"]),
			UnderlyingPrice: number(t, r["underlying_price"])})
		w.terms = append(w.terms, store.OptionTerms{InstrumentID: id, Right: r["right"], Strike: r["strike"],
			ExpirationDate: contracts.Day(r["expiry"])})
	}
	st := w.stores()
	st.Series, st.Account = sampleSeries(t), newestCapture{accountFake{w}}
	st.Stresser = stress.New(bsm.New())
	j, err := New(st, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), sampleDay, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	return byKey(w.lastInsert())["book_risk/mine:USD"]
}

// ladderPnL is the profit and loss of the equity ladder by move.
func ladderPnL(t *testing.T, r strategyresult.Row) map[string]float64 {
	t.Helper()
	var pts []pointJSON
	if err := jsonUnmarshal(factsOf(t, r)["ladder_equity"], &pts); err != nil {
		t.Fatalf("ladder of %s: %v (facts %s)", r.Key, err, r.Facts)
	}
	out := map[string]float64{}
	for _, p := range pts {
		out[p.Move] = *number(t, p.PnL)
	}
	return out
}

func TestBookRiskNoBidLongAtZero(t *testing.T) {
	t.Parallel()
	// covers: A1
	r := runQuotes(t, heldQuote{quoteRow(t, "CPSH", "7.5", "2027-01-15"), "2"})
	if r.Status != "ok" || factsOf(t, r)["worst_loss_USD"] != "0.00" {
		t.Fatalf("row %s %s", r.Status, r.Facts)
	}
	for move, pnl := range ladderPnL(t, r) {
		if pnl != 0 {
			t.Errorf("PnL at %s = %v, want 0: a call far out of the money held at 0", move, pnl)
		}
	}
}

func TestBookRiskNoBidShortAtAsk(t *testing.T) {
	t.Parallel()
	// covers: A2
	call := quoteRow(t, "CPSH", "7.5", "2027-01-15") // no bid, ask 0.05
	atCap := quoteRow(t, "LMND", "60", "2027-01-15")
	atCap["ask"] = "0.25"
	zeroBid := quoteRow(t, "NVO", "50", "2027-01-15")
	zeroBid["bid"] = "0"
	for name, c := range map[string]struct {
		row  map[string]string
		cost float64 // the ask of one contract of 100 shares: what buying the short call back costs
	}{"no bid": {call, 5}, "ask at the cap": {atCap, 25}, "a zero bid": {zeroBid, 1}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := runQuotes(t, heldQuote{c.row, "-1"})
			if r.Status != "ok" {
				t.Fatalf("row %s %s", r.Status, r.Facts)
			}
			pnl := ladderPnL(t, r)
			// valued from the ask: flat without a move, and a fall can win back no more than the ask
			if pnl["0"] != 0 || pnl["-0.15"] <= 0 || pnl["-0.15"] > c.cost || pnl["0.15"] >= 0 {
				t.Fatalf("ladder %v, ask of the contract %v", pnl, c.cost)
			}
		})
	}
}

// wantNoVol is that the only contract held was left out as no_vol and is not listed as held at a conservative price.
func wantNoVol(t *testing.T, r strategyresult.Row) {
	t.Helper()
	f := factsOf(t, r)
	if r.Status != "unknown" || f["unknown_reason"] != "no_vol x1" || f["no_bid"] != "" {
		t.Fatalf("row %s %v", r.Status, f)
	}
}

func TestBookRiskNoBidAboveCapExcluded(t *testing.T) {
	t.Parallel()
	for name, ask := range map[string]string{"above the cap": "0.26", "no ask": "", "a zero ask": "0"} {
		for _, quantity := range []string{"1", "-1"} {
			t.Run(name+" "+quantity, func(t *testing.T) {
				t.Parallel()
				row := quoteRow(t, "LMND", "60", "2027-01-15")
				row["ask"] = ask
				wantNoVol(t, runQuotes(t, heldQuote{row, quantity}))
			})
		}
	}
}

func TestBookRiskNoBidStaleExcluded(t *testing.T) {
	t.Parallel()
	for _, quantity := range []string{"1", "-1"} {
		t.Run(quantity, func(t *testing.T) {
			t.Parallel()
			row := quoteRow(t, "CPSH", "7.5", "2027-01-15")
			row["session_day"] = "2026-12-15" // seven sessions before the run day, two more than allowed
			wantNoVol(t, runQuotes(t, heldQuote{row, quantity}))
		})
	}
}

func TestBookRiskNoBidBookIsComplete(t *testing.T) {
	t.Parallel()
	// covers: A5
	var held []heldQuote
	for _, r := range sampleRows(t, "testdata/option_eod_2026-12-24.txt") {
		quantity := "-1"
		if r["trading_class"] == "CPSH" && r["strike"] == "20" {
			quantity = "3" // the list counts contracts, long or short
		}
		held = append(held, heldQuote{r, quantity})
	}
	r := runQuotes(t, held...)
	f := factsOf(t, r)
	if r.Status != "ok" || f["worst_loss_USD"] == "" {
		t.Fatalf("row %s %v", r.Status, f)
	}
	// ORCL has a bid of 0.01, so it has a mid and is not listed
	want := `[{"underlying":"CPSH","count":4},{"underlying":"LMND","count":1},{"underlying":"NVO","count":1}]`
	if f["no_bid"] != want {
		t.Fatalf("no_bid = %q, want %q", f["no_bid"], want)
	}
}
