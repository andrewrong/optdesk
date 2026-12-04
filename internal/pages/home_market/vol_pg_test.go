//go:build pg

package home_market

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/volpg"
)

// covers: A4
func TestMarketCardReadsPriorityFromDb(t *testing.T) {
	name := pgtest.VolDatabase(t)
	// VIX: FRED has 11-05 only, IBKR (instrument 1) has 11-06; VXN: FRED 11-06, IBKR 11-06 (priority fred first).
	pgtest.VolSeriesPoint(t, name, "VIXCLS", "2026-11-05", 17.0)
	pgtest.VolBar(t, name, 1, "2026-11-06", 18.2)
	pgtest.VolSeriesPoint(t, name, "VXNCLS", "2026-11-06", 21.0)
	pgtest.VolBar(t, name, 2, "2026-11-06", 21.5)
	vr, err := volpg.Open(context.Background(), pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = vr.Close() })

	s := fullSeries()
	s["VIXCLS"], s["VXNCLS"] = nil, nil
	b := build(t, volConfig(vr), s)
	if text, src := volLevel(t, b, "VIX"); text != "18.20" || src != "来源：IBKR 指数日线" {
		t.Fatalf("VIX = %q, %q, want 18.20 from IBKR", text, src)
	}
	if text, src := volLevel(t, b, "VXN"); text != "21.00" || src != "来源：FRED VXNCLS" {
		t.Fatalf("VXN = %q, %q, want 21.00 from FRED", text, src)
	}
}
