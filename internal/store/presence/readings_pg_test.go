//go:build pg

package presence_test

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// The work ledger of ot scheduler reads, as ot_runner, the days of a stock that hold an implied volatility.
func TestImpliedVolDaysReadByTheRunner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	roles := []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages", "ot_w_readings"}
	db := pgtest.NewDatabase(t, roles, "0002_series.sql", "0013_readings.sql", "0045_reading_key.sql",
		"0115_runner_reads_readings.sql")
	admin := pgtest.ConnAs(t, db)
	for _, row := range []struct{ name, subject, day, state, value string }{
		{"market.iv_ibkr", "AAPL", "2026-12-01", "ok", "0.2"},
		{"market.iv_ibkr", "AAPL", "2026-12-02", "missing_input", ""},
		{"market.other", "AAPL", "2026-12-03", "ok", "1"},
		{"market.iv_ibkr", "AAPL", "2026-12-04", "ok", "0.3"},
	} {
		if _, err := admin.Exec(ctx, `INSERT INTO readings.reading (name, version, subject_kind, subject, day, rev, value, unit,
			currency, state, origin, cutoff, job_run_id, recorded_at, rows_sha256)
			VALUES ($1, 1, 'underlying', $2, $3::date, 1, NULLIF($5, '')::numeric, 'decimal', '', $4, 'ibkr', 'session_close',
			gen_random_uuid(), now(), repeat('0', 64))`, row.name, row.subject, row.day, row.state, row.value); err != nil {
			t.Fatal(err)
		}
	}
	r, err := presence.Open(ctx, pgtest.ConnURL(t, db, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	got, err := r.View(ctx, "readings.iv_ibkr", "", "2026-12-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	var days []string
	for _, row := range got {
		if row.Key.Subject != "market.iv_ibkr|underlying|AAPL" {
			t.Errorf("subject %q", row.Key.Subject)
		}
		days = append(days, string(row.Key.Day))
	}
	if len(days) != 2 || days[0] != "2026-12-01" || days[1] != "2026-12-04" {
		t.Errorf("days %v, want 12-01 and 12-04", days)
	}
}

// The days answered with a close the reading refuses (missing, bad_input) are read apart, as days without a value.
func TestImpliedVolNoValueDaysReadByTheRunner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	roles := []string{"ot_owner", "ot_runner", "ot_w_series_fred", "ot_ro_pages", "ot_w_readings"}
	db := pgtest.NewDatabase(t, roles, "0002_series.sql", "0013_readings.sql", "0045_reading_key.sql",
		"0115_runner_reads_readings.sql")
	admin := pgtest.ConnAs(t, db)
	for day, reason := range map[string]int{"2026-12-01": 5, "2026-12-02": 1} {
		if _, err := admin.Exec(ctx, `INSERT INTO readings.reading (name, version, subject_kind, subject, day, rev, unit,
			currency, state, reason_code, origin, cutoff, job_run_id, recorded_at, rows_sha256)
			VALUES ('market.iv_ibkr', 1, 'underlying', '9501', $1::date, 1, 'decimal', '', 'missing_input', $2, 'ibkr',
			'session_close', gen_random_uuid(), now(), repeat('0', 64))`, day, reason); err != nil {
			t.Fatal(err)
		}
	}
	r, err := presence.Open(ctx, pgtest.ConnURL(t, db, "ot_runner"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })

	got, err := r.View(ctx, presence.IvIbkrNoValue, "", "2026-12-01", "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || string(got[0].Key.Day) != "2026-12-01" || got[0].Key.Subject != "market.iv_ibkr|underlying|9501" {
		t.Fatalf("days %+v, want 12-01 only", got)
	}
}
