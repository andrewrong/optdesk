//go:build pg

package market_state_page

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/marketstateapi"
	"github.com/andrewrong/optdesk/internal/pages/macro_page"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/volpg"
)

// covers: A6
func TestMacroAndMarketStateReadPriorityFromDb(t *testing.T) {
	name := pgtest.VolDatabase(t)
	// VIX: FRED has 12-02 only, IBKR has 12-03 (instrument 1); VXN: IBKR only (2); VIX3M: FRED (VXVCLS).
	pgtest.VolSeriesPoint(t, name, "VIXCLS", "2026-11-12", 17.0)
	pgtest.VolBar(t, name, 1, "2026-11-13", 18.0)
	pgtest.VolBar(t, name, 2, "2026-11-13", 22.0)
	pgtest.VolSeriesPoint(t, name, "VXVCLS", "2026-11-13", 20.0)
	ctx := context.Background()
	vr, err := volpg.Open(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = vr.Close() })

	var in marketstateapi.Input
	c := fullConfig(t, sampleResult())
	c.Vol = vr
	c.Market = func(i marketstateapi.Input) marketstateapi.Result { in = i; return sampleResult() }
	b, err := Build(ctx, c, fakeSeries{}, "2026-11-13", time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(in.VIXCLS); n != 2 || in.VIXCLS[1].Value != 18.0 {
		t.Fatalf("VIXCLS %v", in.VIXCLS)
	}
	if !strings.Contains(string(b), labelIBKR) {
		t.Fatalf("no source note in %s", b)
	}

	mc := macro_page.Config{RunID: "r1", BuildID: "b1", Scope: "s1", Zone: testZone, Vol: vr,
		Indicators: []macro_page.Indicator{{SeriesID: "DGS10", Name: "10Y", SourceText: "FRED"}},
		Window:     func(context.Context, time.Time) (int, bool) { return 45, false }}
	mb, err := macro_page.Build(ctx, fakeSeries{}, mc, "2026-11-13", time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mb), "VXN 22.00 [") {
		t.Fatalf("macro lead lacks IBKR VXN: %s", mb)
	}
}
