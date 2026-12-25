package risk_page_test

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// perPosition makes one structure of each ledger position it is given.
type perPosition struct{}

func (perPosition) Evaluate(in compute.StructureInput, _ compute.StructureParams) compute.StructureResult {
	var r compute.StructureResult
	for _, p := range in.Positions {
		r.Structures = append(r.Structures, structure(p.Underlying, "USD", "2026-12-18", "-10", "2"))
	}
	return r
}

// covers: A4
func TestRiskExcludesClosedLegs(t *testing.T) {
	t.Parallel()
	c := withSpot(okConfig(compute.StructureResult{}, stk("AAA", 1, "100", "USD")), "AAA", "BBB")
	c.Structures = func() compute.OptionStructures { return perPosition{} }
	c.StillHeld = func(_ context.Context, _ string, _ contracts.Day,
		ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		return ps[:1], []string{"BBB P100 2026-12-18 (-1)"}
	}
	m, _ := build(t, c, "main")
	// AAA alone: (100 - 10) x 10; the Vega of BBB is not counted either.
	if got := deltaTotal(t, m); got != 900 {
		t.Errorf("delta total = %v", got)
	}
	if got := block(m, "vega")["total"].(map[string]any)["value"]; got != 2.0 {
		t.Errorf("vega total = %v", got)
	}
	notes := m["notes"].([]any)
	if len(notes) != 1 || !strings.Contains(notes[0].(string), "BBB P100") {
		t.Errorf("notes = %v", notes)
	}
}
