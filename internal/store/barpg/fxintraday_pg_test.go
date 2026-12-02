//go:build pg

package barpg

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func intradayRow(rate string, quoted time.Time) contracts.FxRate {
	r := fxRow("2026-11-09", rate)
	r.ReceivedAt, r.QuotedAt = quoted, quoted
	return r
}

func TestFxIntradayUpsertSameRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, admin := openWriter(ctx, t, name), pgtest.ConnAs(t, name)
	t1 := time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC)
	t2 := t1.Add(30 * time.Minute)
	if c, err := st.UpsertFxRatesIntraday(ctx, []contracts.FxRate{intradayRow("153.40", t1)}, "fx_intraday:2026-11-09:1000"); err != nil || c.Written != 1 {
		t.Fatalf("first = %+v, %v", c, err)
	}
	if c, err := st.UpsertFxRatesIntraday(ctx, []contracts.FxRate{intradayRow("153.40", t2)}, "fx_intraday:2026-11-09:1030"); err != nil || c.Written != 1 {
		t.Fatalf("same rate later quote = %+v, %v", c, err)
	}
	var n int
	var rate string
	var quoted time.Time
	err := admin.QueryRow(ctx, `SELECT count(*), max(rate::text), max(quoted_at) FROM obs.fx_rate`).Scan(&n, &rate, &quoted)
	if err != nil || n != 1 || rate != "153.40" || !quoted.Equal(t2) {
		t.Fatalf("rows %d rate %s quoted %v err %v", n, rate, quoted, err)
	}
}

func TestFxEndOfDayFinal(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st, admin := openWriter(ctx, t, name), pgtest.ConnAs(t, name)
	t1 := time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC)
	if _, err := st.UpsertFxRatesIntraday(ctx, []contracts.FxRate{intradayRow("153.40", t1)}, "fx_intraday:2026-11-09:1000"); err != nil {
		t.Fatal(err)
	}
	// an end-of-day value equal to the intraday one still takes the row
	eod := intradayRow("153.4", t1.Add(7*time.Hour))
	if c, err := st.UpsertFxRates(ctx, []contracts.FxRate{eod}, "fx_refresh:2026-11-09"); err != nil || c != (bar.FxWriteCount{Written: 1}) {
		t.Fatalf("eod = %+v, %v", c, err)
	}
	later := intradayRow("160", t1.Add(8*time.Hour))
	if c, err := st.UpsertFxRatesIntraday(ctx, []contracts.FxRate{later}, "fx_intraday:2026-11-09:2300"); err != nil || c != (bar.FxWriteCount{Unchanged: 1}) {
		t.Fatalf("intraday after eod = %+v, %v", c, err)
	}
	var by, rate string
	if err := admin.QueryRow(ctx, `SELECT written_by, rate::text FROM obs.fx_rate`).Scan(&by, &rate); err != nil || by != "fx_refresh:2026-11-09" || rate != "153.4" {
		t.Fatalf("written_by %s rate %s err %v", by, rate, err)
	}
}

func TestFxQuotedAtReadFromView(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := newDatabase(t)
	st := openWriter(ctx, t, name)
	q := time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC)
	if _, err := st.UpsertFxRatesIntraday(ctx, []contracts.FxRate{intradayRow("153.40", q)}, "fx_intraday:2026-11-09:1000"); err != nil {
		t.Fatal(err)
	}
	got, found, err := st.LatestFxRate(ctx, "USDJPY", "2026-11-09")
	if err != nil || !found || !got.QuotedAt.Equal(q) {
		t.Fatalf("latest = %+v %v %v", got, found, err)
	}
}
