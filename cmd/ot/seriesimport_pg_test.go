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

// covers: A5
// TestSeriesImportTwicePG applies the same file twice over a real store: the second run writes 0 rows and the
// stored points keep their value and source revision.
func TestSeriesImportTwicePG(t *testing.T) {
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
	if _, err := c.Exec(ctx, `INSERT INTO obs.series_definition (series_id, unit, currency) VALUES ($1,'percent','') ON CONFLICT DO NOTHING`, impSeries); err != nil {
		t.Fatal(err)
	}
	for i := 100; i < 400; i++ {
		q := fmt.Sprintf(`INSERT INTO obs.series_point VALUES ($1,$2,$2,$2,%f,'present','percent','','2026-12-11T21:30:00Z','fred','orig')`, impVal(i))
		if _, err := c.Exec(ctx, q, impSeries, impDay(i)); err != nil {
			t.Fatal(err)
		}
	}
	f := impFile(t, impLines(0, 400))
	run := func() string {
		a, _ := testApp(t, store.DSNEnvSeriesFred+"="+dsn+"\n")
		var out bytes.Buffer
		a.stdout = &out
		a.deps.openSeries = series.Open
		if err := commands["series-import"](a, []string{"--series", impSeries, "--file", f, "--apply"}); err != nil {
			t.Fatal(err, out.String())
		}
		return out.String()
	}
	if out := run(); !strings.Contains(out, "wrote 100") {
		t.Fatalf("first run:\n%s", out)
	}
	if out := run(); !strings.Contains(out, "wrote 0") {
		t.Fatalf("second run:\n%s", out)
	}
	var n int
	if err := c.QueryRow(ctx, `SELECT count(*) FROM obs.series_point WHERE series_id=$1 AND source_revision='orig'`, impSeries).Scan(&n); err != nil || n != 300 {
		t.Fatalf("original points: %d %v", n, err)
	}
}
