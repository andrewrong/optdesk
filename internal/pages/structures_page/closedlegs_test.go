package structures_page

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A7
func TestClosedLegsNoted(t *testing.T) {
	t.Parallel()
	r := newRig(readResult(t, "list_ok"))
	r.cfg.StillHeld = func(_ context.Context, alias string, _ contracts.Day,
		ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		if alias != "main" {
			return ps, nil
		}
		return ps, []string{"TSM P300 2027-01-08 (-1)", "TSM P290 2027-01-08 (+1)"}
	}
	m := decode(t, r.build(t, "main"))
	want := "疑似已平仓 2 条，等对账单确认：TSM P300 2027-01-08 (-1)、TSM P290 2027-01-08 (+1)"
	if n, _ := m["note"].(string); !strings.HasPrefix(n, want) {
		t.Fatalf("note = %q", n)
	}
}

// covers: A7
func TestClosedLegsNotedOnSpreadLegs(t *testing.T) {
	t.Parallel()
	r := spreadsRig(spreadsResult())
	r.cfg.StillHeld = func(_ context.Context, _ string, _ contracts.Day,
		ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		return ps, []string{"TSM P300 2027-01-08 (-1)", "TSM P290 2027-01-08 (+1)"}
	}
	b := r.buildSpreadsPage(t, "main")
	validateSpreads(t, b)
	want := "疑似已平仓 2 条，等对账单确认：TSM P300 2027-01-08 (-1)、TSM P290 2027-01-08 (+1)"
	if m := spreadsModelOf(t, b); m.Note == nil || !strings.HasPrefix(*m.Note, want) {
		t.Fatalf("note = %v", m.Note)
	}
}
