//go:build pg

package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/series"
)

// covers: A3
// TestMacroViewsReadAsPagesRolePG stores the series and the XNYS session days of the liquidity rows in a real database
// and computes the macro page views through the production openers on the ot_ro_pages line: the series reader of the
// page and openMacroSessions must both be readable by that role, so level, drain and tightness are all available.
func TestMacroViewsReadAsPagesRolePG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	name := pgtest.NewDatabase(t, []string{"ot_w_series_fred", "ot_loader", "ot_ro_pages"},
		"0001_master_session_day.sql", "0002_series.sql", "0003_ops_ledger.sql", "0004_session_day_grant.sql",
		"0005_session_day_loader.sql", "0014_series_unit_index_points.sql", "0028_session_day_view.sql",
		"0043_series_registry.sql", "0090_series_fred_read_grant.sql")
	// The view runs with the rights of its owner ot_owner, who owns the table in production (setup.MigrateUp).
	admin, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(ctx) })
	for _, q := range []string{`GRANT USAGE ON SCHEMA master TO ot_owner`, `GRANT SELECT ON master.session_day TO ot_owner`} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	seedMacroViewSeries(ctx, t, pgtest.ConnURL(t, name, "ot_w_series_fred"))
	seedMacroViewSessions(ctx, t, pgtest.ConnURL(t, name, "ot_loader"))

	pagesDSN := pgtest.ConnURL(t, name, "ot_ro_pages")
	a, _ := testApp(t, store.DSNEnvPages+"="+pagesDSN+"\n")
	a.deps = newDeps()
	ser, err := series.Open(ctx, pagesDSN)
	if err != nil {
		t.Fatalf("open series as ot_ro_pages: %v", err)
	}
	t.Cleanup(func() { _ = ser.Close() })
	sessions, closeSessions := openMacroSessions(ctx, a)
	t.Cleanup(closeSessions)
	if sessions == nil {
		t.Fatal("openMacroSessions gave no reader on the ot_ro_pages line: the tightness row would be a silent gap")
	}
	v := macroViews(sessions, nil)(ctx, ser, "2026-12-10")
	if v.FlowErr != nil {
		t.Errorf("level/drain rows are a gap: %v", v.FlowErr)
	}
	if v.StateErr != nil {
		t.Errorf("tightness row is a gap: %v", v.StateErr)
	}
}

func seedMacroViewSeries(ctx context.Context, t *testing.T, dsn string) {
	t.Helper()
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	for id, byDay := range liqStateRows() {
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
}

func seedMacroViewSessions(ctx context.Context, t *testing.T, dsn string) {
	t.Helper()
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	for d := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC); d.Before(time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)); d = d.AddDate(0, 0, 1) {
		wd := d.Weekday()
		if wd == time.Saturday || wd == time.Sunday {
			continue
		}
		open := d.Add(14*time.Hour + 30*time.Minute)
		if _, err := c.Exec(ctx, `INSERT INTO master.session_day VALUES ('XNYS',$1,true,$2,$3,false)`, d, open, open.Add(6*time.Hour+30*time.Minute)); err != nil {
			t.Fatalf("insert session %s: %v", d.Format("2006-01-02"), err)
		}
	}
}
