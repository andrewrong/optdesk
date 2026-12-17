package optioncandidates

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optioncand"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store"
)

// jpAccounts answers the same positions and values for every alias and day.
type jpAccounts struct {
	positions []store.Position
}

func (a jpAccounts) Positions(context.Context, string, string) ([]store.Position, error) {
	return a.positions, nil
}

func (a jpAccounts) Values(context.Context, string, string) ([]store.AccountValue, error) {
	return []store.AccountValue{{Tag: "AvailableFunds", Value: "5000000", Currency: "JPY"}}, nil
}

func (a jpAccounts) Executions(context.Context, string, string, string) ([]store.Execution, error) {
	return nil, nil
}

// withCall adds a call of 7203 (instrument 111, strike 2600, expiry 2026-12-21) to the chain of the JP fixture.
func (e *jpEnv) withCall() {
	e.terms[111] = store.OptionTerms{InstrumentID: 111, Right: "C", Strike: "2600", Multiplier: "100", ExpirationDate: "2026-12-21"}
	e.open = append(e.open, contracts.OptionOpen{UnderlyingID: 1, InstrumentID: 111, Status: 1, Currency: "JPY",
		Bid: new(float64(20)), Ask: new(float64(21)), BidSize: new(float64(5)), UnderlyingPrice: new(float64(2500)),
		MarketDataType: 1, CaptureID: "o111"})
}

func (e *jpEnv) runWithAccounts(t *testing.T, positions []store.Position) []string {
	t.Helper()
	st := e.stores()
	st.Accounts = jpAccounts{positions: positions}
	st.Aliases = []string{"mine_account"}
	j, err := NewJP(st, optioncand.NewCurrency(), []jobs.WatchEntry{jpEntry("7203", "jp:7203")}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), e.day, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	var kinds []string
	for _, r := range e.written {
		kinds = append(kinds, r.Kind)
	}
	return kinds
}

func countKind(kinds []string, k string) int {
	n := 0
	for _, x := range kinds {
		if x == k {
			n++
		}
	}
	return n
}

func TestJPCoveredCallRows(t *testing.T) {
	t.Parallel()
	// covers: A1
	cases := []struct {
		name   string
		shares string
		want   bool
	}{
		{"holds 500 shares", "500", true},
		{"holds 100 shares", "100", true},
		{"holds no shares", "0", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := loadJP(t)
			e.withCall()
			kinds := e.runWithAccounts(t, []store.Position{
				{Symbol: "7203", SecType: "stock", Quantity: c.shares, AvgCost: "2000", Currency: "JPY"}})
			if got := countKind(kinds, "covered_call") > 0; got != c.want {
				t.Fatalf("covered_call rows present = %v, want %v (kinds %v)", got, c.want, kinds)
			}
			if countKind(kinds, "short_put") == 0 {
				t.Fatalf("no short_put rows: %v", kinds)
			}
		})
	}
}

func TestJPHeldCallGuard(t *testing.T) {
	t.Parallel()
	// covers: A2
	stock := store.Position{Symbol: "7203", SecType: "stock", Quantity: "500", AvgCost: "2000", Currency: "JPY"}
	short := func(strike string) store.Position {
		return store.Position{Symbol: "7203", SecType: "option", Right: "call", Expiry: "2026-12-21", Strike: strike, Quantity: "-1"}
	}
	cases := []struct {
		name string
		held store.Position
		want int
	}{
		{"short call with a quote of the same terms", short("2600"), 1},
		{"short call with no quote of the same terms", short("2700"), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := loadJP(t)
			e.withCall()
			kinds := e.runWithAccounts(t, []store.Position{stock, c.held})
			if got := countKind(kinds, "held_call_guard"); got != c.want {
				t.Fatalf("held_call_guard rows = %d, want %d (kinds %v)", got, c.want, kinds)
			}
		})
	}
}
