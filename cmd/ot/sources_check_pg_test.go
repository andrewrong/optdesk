//go:build pg

package main

import (
	"context"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/contracts/gen"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/barpg"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/series"
)

// tableCounts is the row count of the three tables the check reads.
func tableCounts(t *testing.T, db string) [3]int {
	t.Helper()
	c := pgtest.ConnAs(t, db)
	var n [3]int
	for i, tbl := range []string{"obs.price_bar", "obs.fx_rate", "obs.series_point"} {
		if err := c.QueryRow(context.Background(), "SELECT count(*) FROM "+tbl).Scan(&n[i]); err != nil {
			t.Fatalf("count %s: %v", tbl, err)
		}
	}
	return n
}

// covers: A3
func TestSourcesCheckWritesNothing(t *testing.T) {
	t.Parallel()
	db := pgtest.VolDatabase(t)
	pgtest.VolBar(t, db, 1, "2026-12-03", 20.04)
	pgtest.VolSeriesPoint(t, db, "VIXCLS", "2026-12-03", 20.04)
	before := tableCounts(t, db)

	ctx := context.Background()
	bars, err := barpg.Open(ctx, pgtest.ConnURL(t, db, "ot_w_bar"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bars.Close() })
	ser, err := series.Open(ctx, pgtest.ConnURL(t, db, "ot_w_series_fred"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ser.Close() })
	cp := newCheckCapture()
	cb, cs := cp.barStore(bars), cp.seriesStore(ser)

	day := types.SerializableDate{Time: time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)}
	now := time.Date(2026, 12, 4, 21, 0, 0, 0, time.UTC)
	rows := []contracts.PriceBar{{InstrumentID: 1, Basis: gen.PriceBarBasisTrades, SessionDay: day, Open: "20", High: "21", Low: "19", Close: "20.5",
		Currency: "USD", Source: gen.PriceBarSource("ibkr"), AdjustEpoch: 1, ReceivedAt: now}}
	if _, err := cb.(bar.PriceBarUpserter).UpsertPriceBars(ctx, rows, "check"); err != nil {
		t.Fatal(err)
	}
	if _, err := cb.(bar.PriceBarReplacer).ReplacePriceBars(ctx, rows, "check"); err != nil {
		t.Fatal(err)
	}
	if _, err := cb.InsertFxRates(ctx, []contracts.FxRate{{Pair: "USDJPY", Rate: "150.1", RateDay: day, QuotedAt: now, ReceivedAt: now,
		Source: gen.FxRateSourceIbkrMidpoint}}); err != nil {
		t.Fatal(err)
	}
	v := 20.5
	if err := cs.InsertSeriesPoints(ctx, []contracts.SeriesPoint{{SeriesID: "VIXCLS", ObservationDate: day, RealtimeStart: day, RealtimeEnd: day,
		Value: &v, Status: "present", Unit: "index_points", Source: "fred", PublishedAt: now}}); err != nil {
		t.Fatal(err)
	}
	if got := tableCounts(t, db); got != before {
		t.Fatalf("row counts %v after the check wrote, want %v", got, before)
	}
	if len(cp.prices) != 2 || len(cp.fx) != 1 || len(cp.points) != 1 {
		t.Fatalf("captured %d bars, %d rates, %d points", len(cp.prices), len(cp.fx), len(cp.points))
	}
}
