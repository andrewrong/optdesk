//go:build pg

package volpg

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// covers: A1
func TestVolPriorityRejectsBadConfig(t *testing.T) {
	t.Parallel()
	name := pgtest.VolDatabase(t)
	c := pgtest.ConnAs(t, name)
	ctx := context.Background()
	cases := map[string]string{
		"source outside fred and ibkr": `INSERT INTO obs.vol_priority (metric, source, source_key, priority) VALUES ('VIX', 'yfinance', 'VIX', 3)`,
		"metric that does not exist":   `INSERT INTO obs.vol_priority (metric, source, source_key, priority) VALUES ('MOVE', 'fred', 'MOVE', 1)`,
		"priority below one":           `UPDATE obs.vol_priority SET priority = 0 WHERE metric = 'VIX' AND source = 'ibkr'`,
		"two sources at one priority":  `UPDATE obs.vol_priority SET priority = 1 WHERE metric = 'VIX' AND source = 'ibkr'`,
	}
	for what, q := range cases {
		if _, err := c.Exec(ctx, q); err == nil {
			t.Errorf("%s: the configuration was accepted: %s", what, q)
		}
	}
	var n int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM obs.vol_priority`).Scan(&n); err != nil || n != 8 {
		t.Errorf("seed rows = %d, %v, want 8 (fred 1, ibkr 2 for four metrics)", n, err)
	}
}

// covers: A2
func TestVolPrioritySwapByOneUpdate(t *testing.T) {
	t.Parallel()
	name := pgtest.VolDatabase(t)
	pgtest.VolSeriesPoint(t, name, "VIXCLS", "2026-12-03", 20.0)
	pgtest.VolBar(t, name, 1, "2026-12-03", 20.04)
	ctx := context.Background()
	r, err := Open(ctx, pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	pts, err := r.VolPoints(ctx, "VIXCLS", "2026-12-01", "2026-12-04")
	if err != nil || len(pts) != 1 || pts[0].Source != vol.SourceFred || pts[0].Value != 20.0 {
		t.Fatalf("before the swap: %+v, %v, want fred 20", pts, err)
	}

	c := pgtest.ConnAs(t, name)
	if _, err := c.Exec(ctx, `UPDATE obs.vol_priority SET priority = 3 - priority WHERE metric = 'VIX'`); err != nil {
		t.Fatalf("swap by one UPDATE: %v", err)
	}
	pts, err = r.VolPoints(ctx, "VIXCLS", "2026-12-01", "2026-12-04")
	if err != nil || len(pts) != 1 || pts[0].Source != vol.SourceIBKR || pts[0].Value != 20.04 {
		t.Fatalf("after the swap: %+v, %v, want ibkr 20.04", pts, err)
	}
	if _, err := r.VolPoints(ctx, "SP500", "2026-12-01", "2026-12-04"); err == nil {
		t.Error("an id no metric has was read")
	}
}
