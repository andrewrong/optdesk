package optioncandidates

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optioncand"
	"github.com/andrewrong/optdesk/internal/store"
)

// setHeld replaces the positions of both aliases; the con_id is a broker id that is not an instrument id.
func setHeld(f *fakes, pos ...store.Position) {
	f.positions = map[string][]store.Position{"mine_account": pos, "wife_account": pos}
}

func TestHeldGuardMatchesByTerms(t *testing.T) {
	t.Parallel()
	// covers: A1
	f, st := heldFakes(10.4)
	setHeld(f, store.Position{Symbol: "ABC", SecType: "option", Right: "call", ConID: 700123,
		Expiry: "2026-12-11", Strike: "100.00", Quantity: "-1"})
	if res := buildCalls(t, st, &fakeDividends{}, optioncand.New()).Run(context.Background(), runDay, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	rows := guardRows(t, f)
	if len(rows) != 2 || rows[0].InstrumentID != 21 || rows[1].InstrumentID != 21 {
		t.Fatalf("guard rows %+v", rows)
	}
}

func TestHeldGuardUnmatchedSkipped(t *testing.T) {
	t.Parallel()
	// covers: A2
	f, st := heldFakes(10.4)
	setHeld(f, store.Position{Symbol: "ABC", SecType: "option", Right: "call", ConID: 700123,
		Expiry: "2027-01-15", Strike: "100", Quantity: "-1"})
	if res := buildCalls(t, st, &fakeDividends{}, optioncand.New()).Run(context.Background(), runDay, nil); res.Err != nil {
		t.Fatal(res.Err)
	}
	if rows := guardRows(t, f); len(rows) != 0 {
		t.Fatalf("guard rows %+v", rows)
	}
}
