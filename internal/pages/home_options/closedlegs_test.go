package home_options_test

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// A leg suspected closed leaves the open premium and max loss tiles; the premium already sold stays counted.
func TestHomeOptionTilesExcludeClosedLegs(t *testing.T) {
	t.Parallel()
	before := cardOf(t, okCfg())
	c := okCfg()
	c.StillHeld = func(_ context.Context, _ string, _ contracts.Day,
		ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		held := slices.DeleteFunc(slices.Clone(ps), func(p compute.LedgerPosition) bool { return p.PositionID == "main:t2:1" })
		return held, []string{"AAA P100 2027-01-08 (-2)"}
	}
	got := cardOf(t, c)
	// main:t2:1 is the USD put sold for 300 less 2 commission
	open := figOf(before, "open_premium_usd")["value"].(float64) - 298
	if v := figOf(got, "open_premium_usd")["value"].(float64); diff(v, open) {
		t.Errorf("open premium = %v, want %v", v, open)
	}
	if v, was := figOf(got, "sold_count_month")["value"], figOf(before, "sold_count_month")["value"]; v != was {
		t.Errorf("sold count = %v, want %v", v, was)
	}
	want := "疑似已平仓 1 条，等对账单确认：AAA P100 2027-01-08 (-2)"
	notes, _ := got["notes"].([]any)
	if !slices.Contains(notes, any(want)) {
		t.Errorf("notes = %v", notes)
	}
}
