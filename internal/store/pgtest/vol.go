package pgtest

import (
	"context"
	"testing"
)

// VolRoles are the roles the vol tests create.
var VolRoles = []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages", "ot_w_bar", "ot_w_datacheck"}

// VolDatabase makes a database with the real tables of obs.series_point and obs.price_bar (migrations 0002, 0014, 0021,
// 0041 and 0064), a stand-in master.instrument that has the three columns the vol view reads, and migration 0083
// (the priority table and its views). The index instruments of the four metrics are inserted: instrument ids
// 1 to 4 for VIX, VXN, RVX and VIX3M.
func VolDatabase(t testing.TB) string {
	t.Helper()
	ctx := context.Background()
	name := NewDatabase(t, VolRoles, "0002_series.sql", "0014_series_unit_index_points.sql", "0021_bars.sql",
		"0041_price_bar_repair.sql", "0064_price_bar_source.sql")
	c := ConnAs(t, name)
	for _, q := range []string{
		`CREATE SCHEMA IF NOT EXISTS master`,
		`CREATE TABLE master.instrument (instrument_id bigint PRIMARY KEY, instrument_type text NOT NULL, name text NOT NULL)`,
		`ALTER TABLE master.instrument OWNER TO ot_owner`,
		`INSERT INTO master.instrument VALUES (1, 'index', 'VIX'), (2, 'index', 'VXN'), (3, 'index', 'RVX'), (4, 'index', 'VIX3M')`,
	} {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	applyUp(ctx, t, c, "0083_vol_priority.sql")
	return name
}

// VolSeriesPoint stores one FRED point of the series for the day (as the administrator).
func VolSeriesPoint(t testing.TB, db, seriesID, day string, value float64) {
	t.Helper()
	ctx := context.Background()
	c := ConnAs(t, db)
	if _, err := c.Exec(ctx, `INSERT INTO obs.series_definition (series_id, unit) VALUES ($1, 'index_points') ON CONFLICT DO NOTHING`, seriesID); err != nil {
		t.Fatalf("series definition: %v", err)
	}
	if _, err := c.Exec(ctx, `INSERT INTO obs.series_point (series_id, observation_date, realtime_start, realtime_end, value, status, unit, `+
		`currency, published_at, source, source_revision) VALUES ($1, $2::date, $2::date, $2::date, $3, 'present', 'index_points', '', now(), 'fred', 'r1')`,
		seriesID, day, value); err != nil {
		t.Fatalf("series point: %v", err)
	}
}

// VolBar stores one IBKR trades bar of the instrument for the day with the close as given.
func VolBar(t testing.TB, db string, instrumentID int, day string, closePrice float64) {
	t.Helper()
	c := ConnAs(t, db)
	if _, err := c.Exec(context.Background(), `INSERT INTO obs.price_bar (instrument_id, session_day, basis, open, high, low, close, `+
		`currency, source, received_at) VALUES ($1, $2::date, 'trades', $3, $3, $3, $3, 'USD', 'ibkr', now())`,
		instrumentID, day, closePrice); err != nil {
		t.Fatalf("price bar: %v", err)
	}
}
