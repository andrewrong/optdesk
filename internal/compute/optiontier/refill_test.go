package optiontier

import (
	"reflect"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
)

// capped is a fit row with the bid b that the candidates job dropped only for the per-company cap.
func capped(key, co, b string) optiontierapi.Row {
	return mk(key, co, func(r *optiontierapi.Row) { r.Bid = b; overCap(r) })
}

// The page hid every row the candidates job kept, so only over_cap rows are left.
func TestBlocksRefillWhenKeptRowsHidden(t *testing.T) {
	t.Parallel()
	// covers: A1
	b := blockOf(t,
		capped("b2", "A", "2"), capped("b5", "A", "5"), capped("b1", "A", "1"),
		capped("b4", "A", "4"), capped("b3", "A", "3"),
	)
	if want := []string{"b5", "b4", "b3"}; !reflect.DeepEqual(b.Shown, want) {
		t.Errorf("Shown = %v, want %v", b.Shown, want)
	}
	if b.State != optiontierapi.StateSellable || b.Best != "67.5926" || b.NFit != 3 || b.NCheck != 0 {
		t.Errorf("State %s Best %q NFit %d NCheck %d", b.State, b.Best, b.NFit, b.NCheck)
	}
	if want := []string{"b2", "b1"}; !reflect.DeepEqual(b.Folded, want) {
		t.Errorf("Folded = %v, want %v", b.Folded, want)
	}
	if want := []optiontierapi.GreyCount{{Code: optiontierapi.FoldOverCap, N: 2}}; !reflect.DeepEqual(b.Why, want) || b.NOpen != 2 {
		t.Errorf("Why = %v NOpen = %d", b.Why, b.NOpen)
	}
}

func TestBlocksRefilledCompanyOrder(t *testing.T) {
	t.Parallel()
	// covers: A3
	var got []string
	for _, b := range blocksOf(t, DefaultParams(),
		mk("1", "A-low", bid("2")),
		capped("2", "B-refilled", "3"),
		mk("3", "C-high", bid("4")),
		mk("4", "D-outband", rowOutBand),
	) {
		got = append(got, b.Company)
	}
	if want := []string{"C-high", "B-refilled", "A-low", "D-outband"}; !reflect.DeepEqual(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

// Rows outside the band for another reason never refill, however high their yield.
func TestBlocksRefillKeepsOtherFolds(t *testing.T) {
	t.Parallel()
	// covers: A4
	out := func(key, reason string) optiontierapi.Row {
		return mk(key, "A", func(r *optiontierapi.Row) { r.Bid = "9"; stored(reason)(r) })
	}
	b := blockOf(t,
		out("low", "otm_low:1:5-15"),
		out("high", "otm_high:16:5-15"),
		out("delta", "delta_out:0.45:0.15-0.3"),
		mk("oi", "A", func(r *optiontierapi.Row) {
			r.Bid = "9"
			r.Marks = []string{"no_open_interest", markNotInStrategy, "over_cap:3"}
		}),
		capped("cap", "A", "1"),
	)
	if want := []string{"cap"}; !reflect.DeepEqual(b.Shown, want) {
		t.Errorf("Shown = %v, want %v", b.Shown, want)
	}
	want := []optiontierapi.GreyCount{
		{Code: optiontierapi.FoldNoOpenInterest, N: 1}, {Code: optiontierapi.FoldOTMLow, N: 1},
		{Code: optiontierapi.FoldOTMHigh, N: 1}, {Code: optiontierapi.FoldDeltaOut, N: 1},
	}
	if !reflect.DeepEqual(b.Why, want) || b.NOpen != 4 {
		t.Errorf("Why = %v NOpen = %d", b.Why, b.NOpen)
	}
}

func TestBlocksRefillUpToCap(t *testing.T) {
	t.Parallel()
	// covers: A2
	b := blockOf(t,
		capped("c2", "A", "2"), mk("own", "A", bid("1")), capped("c5", "A", "5"),
		capped("c3", "A", "3"), capped("c4", "A", "4"),
	)
	if want := []string{"c5", "c4", "own"}; !reflect.DeepEqual(b.Shown, want) {
		t.Errorf("Shown = %v, want %v", b.Shown, want)
	}
	if b.Best != "67.5926" || b.NFit != 3 {
		t.Errorf("Best %q NFit %d", b.Best, b.NFit)
	}
	if want := []string{"c3", "c2"}; !reflect.DeepEqual(b.Folded, want) {
		t.Errorf("Folded = %v, want %v", b.Folded, want)
	}
	if want := []optiontierapi.GreyCount{{Code: optiontierapi.FoldOverCap, N: 2}}; !reflect.DeepEqual(b.Why, want) || b.NOpen != 2 {
		t.Errorf("Why = %v NOpen = %d", b.Why, b.NOpen)
	}
	if want := []string{"c5", "c4", "c3", "c2", "own"}; !reflect.DeepEqual(b.InRange, want) {
		t.Errorf("InRange = %v, want %v", b.InRange, want)
	}
}
