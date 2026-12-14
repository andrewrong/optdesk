//go:build pg

package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/series"
)

// covers: A6
// TestLiquidityExplainOnStoredSeriesPG stores the FRED series of one historical week (values in whole USD, as the
// fred_series job stores them) in a real database and runs ot liquidity explain over the real series store.
func TestLiquidityExplainOnStoredSeriesPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_w_series_fred"}, "0002_series.sql", "0003_ops_ledger.sql",
		"0014_series_unit_index_points.sql", "0043_series_registry.sql", "0090_series_fred_read_grant.sql")
	dsn := pgtest.ConnURL(t, name, "ot_w_series_fred")
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	for id, byDay := range liqRows() {
		if _, err := c.Exec(ctx, `INSERT INTO obs.series_definition (series_id, unit, currency) VALUES ($1,'ccy_amount','USD') ON CONFLICT DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
		for day, v := range byDay {
			q := fmt.Sprintf(`INSERT INTO obs.series_point VALUES ($1,$2,$2,'9999-12-31',%f,'present','ccy_amount','USD','2026-12-11T21:30:00Z','fred','r1')`, v)
			if _, err := c.Exec(ctx, q, id, day); err != nil {
				t.Fatalf("insert %s %s: %v", id, day, err)
			}
		}
	}
	a, _ := testApp(t, store.DSNEnvPages+"="+dsn+"\n")
	var out bytes.Buffer
	a.stdout = &out
	a.deps.openSeries = series.Open
	if err := commands["liquidity"](a, []string{"explain", "2026-12-10"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"6610000000000", "h41-flow-v1", "放水", "2026-12-11T21:30:00Z"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q missing:\n%s", want, out.String())
		}
	}
}
