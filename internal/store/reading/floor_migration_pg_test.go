//go:build pg

package reading

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func sampleRows(t *testing.T, file string) [][]string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n")[1:] {
		out = append(out, strings.Split(line, "\t"))
	}
	return out
}

func seedReading(t *testing.T, c *pgx.Conn, name string, version int, subject, day, state, value string) {
	t.Helper()
	ctx := context.Background()
	if value == "NULL" {
		value = ""
	}
	if _, err := c.Exec(ctx, `INSERT INTO readings.reading (name, version, subject_kind, subject, day, rev, value, unit,
		currency, state, reason_code, origin, cutoff, job_run_id, recorded_at, rows_sha256)
		VALUES ($1, $2, 'underlying', $3, $4::text::date, 1, NULLIF($6, '')::numeric, 'decimal', '', $5,
		CASE WHEN $5 = 'ok' THEN NULL ELSE 1 END, 'ibkr', 'session_close', gen_random_uuid(), now(), repeat('0', 64))`,
		name, version, subject, day, state, value); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, `INSERT INTO readings.reading_input (name, version, subject_kind, subject, day, rev, ord,
		input_table, code_version, convention_version) VALUES ($1, $2, 'underlying', $3, $4::text::date, 1, 0, 't', 'c', 'v')`,
		name, version, subject, day); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, `INSERT INTO readings.reading_input_key (name, version, subject_kind, subject, day, rev, ord,
		key_ord, input_key) VALUES ($1, $2, 'underlying', $3, $4::text::date, 1, 0, 0, 'k')`,
		name, version, subject, day); err != nil {
		t.Fatal(err)
	}
}

// The migration gives every stored floor value of a Japanese stock a missing version and keeps the old one, leaves a
// US value of the same number alone, and marks missing the three figures of a floor day and of the newest day of 6981
// and 9501. An older figure of a day with a real value stays.
func TestFloorIvMigrationPG(t *testing.T) {
	t.Parallel()
	// covers: A6
	ctx := context.Background()
	name := newDatabase(t)
	admin := pgtest.ConnAs(t, name)
	// Only the columns of master.instrument the migration reads.
	if _, err := admin.Exec(ctx, `CREATE SCHEMA master;
		CREATE TABLE master.instrument (symbol text, currency char(3), instrument_type text);
		INSERT INTO master.instrument VALUES ('6981', 'JPY', 'stock'), ('9501', 'JPY', 'stock'), ('8058', 'JPY', 'stock'),
		('N225', 'JPY', 'index'), ('AAPL', 'USD', 'stock')`); err != nil {
		t.Fatal(err)
	}
	for _, r := range sampleRows(t, "iv_floor_sample.txt") {
		seedReading(t, admin, "market.iv_ibkr", 1, r[0], r[1], r[2], r[4])
	}
	versions := map[string]int{"market.ivp_ibkr": 2, "market.ivr_ibkr": 1, "market.vol_edge": 1}
	for _, r := range sampleRows(t, "iv_floor_figures.txt") {
		seedReading(t, admin, r[0], versions[r[0]], r[1], r[2], r[3], r[4])
	}
	seedReading(t, admin, "market.ivr_ibkr", 1, "9501", "2026-12-23", "ok", "0")   // of a floor day: missing
	seedReading(t, admin, "market.ivp_ibkr", 2, "6981", "2026-07-28", "ok", "0.2") // of a floor day: missing
	seedReading(t, admin, "market.ivr_ibkr", 1, "6981", "2026-12-23", "ok", "0.5") // of a day with a value: stays
	for _, s := range []string{"AAPL", "N225"} {
		seedReading(t, admin, "market.iv_ibkr", 1, s, "2026-12-24", "ok", "0.190494")
	}

	applyUp(t, admin, "0119_iv_floor_missing.sql")
	applyUp(t, admin, "0119_iv_floor_missing.sql") // a second run changes nothing

	st, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_readings"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	latest := func(figure, subject, day string) contracts.ReadingRecord {
		got, err := st.LatestReadings(ctx, figure, "underlying", subject, contracts.Day(day), contracts.Day(day))
		if err != nil || len(got) != 1 {
			t.Fatalf("%s %s %s: %+v, %v", figure, subject, day, got, err)
		}
		return got[0]
	}
	for _, c := range []struct {
		figure, subject, day string
		missing              bool
	}{
		{"market.iv_ibkr", "9501", "2026-12-25", true},
		{"market.iv_ibkr", "6981", "2026-07-28", true},
		{"market.iv_ibkr", "6981", "2026-08-12", false},
		{"market.iv_ibkr", "8058", "2026-12-25", false},
		{"market.iv_ibkr", "AAPL", "2026-12-24", false},
		{"market.iv_ibkr", "N225", "2026-12-24", false},
		{"market.ivp_ibkr", "6981", "2026-12-24", true},
		{"market.ivr_ibkr", "9501", "2026-12-24", true},
		{"market.vol_edge", "9501", "2026-12-24", true},
		{"market.ivr_ibkr", "9501", "2026-12-23", true},
		{"market.ivp_ibkr", "6981", "2026-07-28", true},
		{"market.ivr_ibkr", "6981", "2026-12-23", false},
	} {
		r := latest(c.figure, c.subject, c.day)
		missing := string(r.State) == "missing_input" && r.Value == nil && r.ReasonCode != nil && *r.ReasonCode == 5
		if missing != c.missing || (!c.missing && string(r.State) != "ok") || len(r.Inputs) != 1 {
			t.Errorf("%s %s %s = %+v, want missing %v", c.figure, c.subject, c.day, r, c.missing)
		}
	}
	// The old version is kept beside the new one; there is one new one only.
	if got := count1(t, admin, `SELECT count(*) FROM readings.reading WHERE name = 'market.iv_ibkr' AND subject = '9501'
		AND day = '2026-12-25'`); got != 2 {
		t.Errorf("rows of 9501 on 12-25 = %d, want 2", got)
	}
	if got := count1(t, admin, `SELECT count(*) FROM readings.reading WHERE name = 'market.iv_ibkr' AND subject = '9501'
		AND day = '2026-12-25' AND version = 1 AND state = 'ok' AND value = 0.190494`); got != 1 {
		t.Errorf("old version of 9501 on 12-25 = %d, want 1", got)
	}
}
