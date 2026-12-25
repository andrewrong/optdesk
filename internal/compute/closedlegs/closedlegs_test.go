package closedlegs_test

import (
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/closedlegs"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func lot(id, sym, strike, qty string) compute.LedgerPosition {
	return compute.LedgerPosition{PositionID: id, Underlying: sym, Status: "open", Right: "P", Strike: strike,
		Expiry: "20270108", Quantity: qty, Multiplier: "100", PremiumIncome: "400.0000", Commissions: "2.0000"}
}

func held(sym, strike, qty string) compute.HeldOption {
	return compute.HeldOption{Underlying: sym, Right: "P", Strike: strike, Expiry: "2027-01-08", Quantity: qty}
}

func ids(ps []compute.LedgerPosition) []string {
	out := []string{}
	for _, p := range ps {
		out = append(out, p.PositionID+" "+p.Quantity)
	}
	return out
}

// covers: A1
func TestClosedLegGoneFromNewerCapture(t *testing.T) {
	t.Parallel()
	done := lot("d", "AMD", "90", "-1")
	done.Status = "expired"
	got := closedlegs.Classify(closedlegs.Input{
		Positions:  []compute.LedgerPosition{lot("a", "TSM", "300", "-1"), lot("b", "TSM", "290", "1"), lot("c", "NVDA", "100", "-1"), done},
		Capture:    []compute.HeldOption{held("NVDA", "100.0", "-1")},
		CaptureDay: "2026-12-24", StatementDay: "2026-12-23",
	})
	if want := []string{"c -1", "d -1"}; !reflect.DeepEqual(ids(got.Held), want) {
		t.Errorf("held = %v, want %v", ids(got.Held), want)
	}
	wantLegs := []closedlegs.Leg{
		{PositionID: "a", State: closedlegs.StateSuspectedClosed, Quantity: "-1"},
		{PositionID: "b", State: closedlegs.StateSuspectedClosed, Quantity: "1"},
		{PositionID: "c", State: closedlegs.StateHeld, Quantity: "-1"},
	}
	if !reflect.DeepEqual(got.Legs, wantLegs) {
		t.Errorf("legs = %+v", got.Legs)
	}
	if want := []string{"TSM P300 2027-01-08 (-1)", "TSM P290 2027-01-08 (+1)"}; !reflect.DeepEqual(got.Closed, want) {
		t.Errorf("closed = %v, want %v", got.Closed, want)
	}
}

// covers: A2
func TestClosedLegKeptWithoutNewerCapture(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name               string
		capture, statement contracts.Day
		state              closedlegs.State
	}{
		{"no capture", "", "2026-12-23", closedlegs.StateNoCapture},
		{"same day as statement", "2026-12-23", "2026-12-23", closedlegs.StateHeld},
		{"older than statement", "2026-12-22", "2026-12-23", closedlegs.StateHeld},
		{"statement unknown", "2026-12-24", "", closedlegs.StateHeld},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := closedlegs.Classify(closedlegs.Input{
				Positions:  []compute.LedgerPosition{lot("a", "TSM", "300", "-1")},
				CaptureDay: c.capture, StatementDay: c.statement,
			})
			want := []closedlegs.Leg{{PositionID: "a", State: c.state, Quantity: "-1"}}
			if !reflect.DeepEqual(got.Legs, want) || !reflect.DeepEqual(ids(got.Held), []string{"a -1"}) || len(got.Closed) != 0 {
				t.Errorf("got %+v", got)
			}
		})
	}
}

// covers: A3
func TestClosedLegPartialQuantity(t *testing.T) {
	t.Parallel()
	// two lots of one contract, 3 short in the ledger, 1 in the capture: the newest lot keeps the 1
	got := closedlegs.Classify(closedlegs.Input{
		Positions:  []compute.LedgerPosition{lot("old", "TSM", "300", "-1"), lot("new", "TSM", "300", "-2")},
		Capture:    []compute.HeldOption{held("TSM", "300", "-1")},
		CaptureDay: "2026-12-24", StatementDay: "2026-12-23",
	})
	if len(got.Held) != 1 {
		t.Fatalf("held = %v", ids(got.Held))
	}
	p := got.Held[0]
	if p.PositionID != "new" || p.Quantity != "-1" || p.PremiumIncome != "200.0000" || p.Commissions != "1.0000" {
		t.Errorf("held lot = %+v", p)
	}
	wantLegs := []closedlegs.Leg{
		{PositionID: "old", State: closedlegs.StateSuspectedClosed, Quantity: "-1"},
		{PositionID: "new", State: closedlegs.StateHeld, Quantity: "-1"},
		{PositionID: "new", State: closedlegs.StateSuspectedClosed, Quantity: "-1"},
	}
	if !reflect.DeepEqual(got.Legs, wantLegs) {
		t.Errorf("legs = %+v", got.Legs)
	}
	if want := []string{"TSM P300 2027-01-08 (-2)"}; !reflect.DeepEqual(got.Closed, want) {
		t.Errorf("closed = %v, want %v", got.Closed, want)
	}
}
