package household_page_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// closedBBB says the BBB leg is no longer in the capture.
func closedBBB(_ context.Context, _ string, _ contracts.Day,
	ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
	if !slices.ContainsFunc(ps, func(p compute.LedgerPosition) bool { return p.Underlying == "BBB" }) {
		return ps, nil
	}
	held := slices.DeleteFunc(slices.Clone(ps), func(p compute.LedgerPosition) bool { return p.Underlying == "BBB" })
	return held, []string{"BBB P50 2027-01-08 (-1)"}
}

// covers: A5
func TestHouseholdExcludesClosedLegs(t *testing.T) {
	t.Parallel()
	r := riskRig()
	r.c.StillHeld = closedBBB
	m, _ := r.build(t)
	// main still owes 2 x 100 x 50 = 10000; the 5000 of wife's BBB put is gone
	if st := blockRows(m, "stress"); rowText(st[1]) != "$10,000.00" {
		t.Errorf("assignment cash = %v", st[1])
	}
	for _, name := range []string{"obligations", "stress", "concentration"} {
		for _, row := range blockRows(m, name) {
			if n, _ := row["name"].(string); strings.Contains(n, "BBB") {
				t.Errorf("%s still lists %v", name, row)
			}
		}
	}
	want := "疑似已平仓 1 条，等对账单确认：BBB P50 2027-01-08 (-1)"
	if !slices.Contains(strs(m["lead_notes"]), want) {
		t.Errorf("lead notes = %v", m["lead_notes"])
	}
}
