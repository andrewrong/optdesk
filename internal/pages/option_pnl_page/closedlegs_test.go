package option_pnl_page

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// covers: A6
func TestPnlCashExcludesClosedLegs(t *testing.T) {
	t.Parallel()
	r := newRig()
	a := lotPos("p1", "AAA", "101", "190.00", "open") // 2 contracts x 100 x 190
	b := lotPos("p2", "CCC", "303", "38.00", "open")
	r.replay.positions = []compute.LedgerPosition{a, b}
	r.attr.results["190.00"] = res("1", "1", "1", "1", "1", "", "-1", "0", "100")
	r.attr.results["38.00"] = res("1", "1", "1", "1", "1", "", "-1", "0", "100")
	r.cfg.StillHeld = func(_ context.Context, _ string, _ contracts.Day,
		ps []compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		var held []compute.LedgerPosition
		for _, p := range ps {
			if p.Underlying != "CCC" {
				held = append(held, p)
			}
		}
		return held, []string{"CCC"}
	}
	got := cashLines(r.build(t))
	if len(got) != 1 || got[0].Text != "$38,000.00 · 2 张合约 · 1 个仓位" {
		t.Fatalf("lines = %+v", got)
	}
}

// covers: A7
func TestPnlClosedLegsInNotes(t *testing.T) {
	t.Parallel()
	r := newRig()
	a := lotPos("p1", "CCC", "303", "38.00", "open")
	r.replay.positions = []compute.LedgerPosition{a}
	r.attr.results["38.00"] = res("1", "1", "1", "1", "1", "", "-1", "0", "100")
	r.cfg.StillHeld = func(context.Context, string, contracts.Day,
		[]compute.LedgerPosition) ([]compute.LedgerPosition, []string) {
		return nil, []string{"CCC P38.00 2026-12-18 (-2)"}
	}
	got := r.build(t)
	want := "疑似已平仓 1 条，等对账单确认：CCC P38.00 2026-12-18 (-2)"
	if !slices.Contains(got.Notes, want) {
		t.Errorf("notes = %v", got.Notes)
	}
}
