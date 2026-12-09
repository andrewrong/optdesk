//go:build pg

package ops

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
)

func contractsDay(s string) contracts.Day { return contracts.Day(s) }

const covDayPG = "2026-11-12"

// newCoverageDatabase is newDatabase plus the Up sections of 0051, 0076, 0095 and 0098.
func newCoverageDatabase(t *testing.T) string {
	t.Helper()
	name := newDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0051_coverage_view.sql")
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0076_coverage_before_enable.sql")
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0095_coverage_partial.sql")
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0098_coverage_unfillable.sql")
	return name
}

func covExec(t *testing.T, c *pgx.Conn, sql string, args ...any) {
	t.Helper()
	if _, err := c.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func covExpect(t *testing.T, c *pgx.Conn, ds string, keys ...string) {
	t.Helper()
	for _, k := range keys {
		covExec(t, c, `INSERT INTO ops.capture_expected_key VALUES ($1, 'plan', $2, $3)`, covDayPG, ds, k)
	}
}

func covPresent(t *testing.T, c *pgx.Conn, ds, key, status string) {
	t.Helper()
	covExec(t, c, `INSERT INTO ops.capture_present VALUES ($1, $2, $3, $4)`, covDayPG, ds, key, status)
}

// covRun inserts a finished run row of the key; at orders the rows of one key (the later the newer).
func covRun(t *testing.T, c *pgx.Conn, id, ds, key, status, errCode, reason string, minute int) {
	t.Helper()
	covExec(t, c, `INSERT INTO ops.capture_run (run_id, session_day, dataset_id, subject_key, status, finished_at, error_code, reason_code)
		VALUES ($1, $2, $3, $4, $5, timestamptz '2026-11-12 12:00:00+00' + make_interval(mins => $6), $7, $8)`,
		id, covDayPG, ds, key, status, minute, errCode, reason)
}

type covRow struct {
	keys, ok, noValue, expired, missing int
	missingKeys                         []string
	notApplicable                       int
	partial                             int
	missedKeys                          []string
}

func covRead(t *testing.T, name, ds string) covRow {
	t.Helper()
	r, err := OpenCoverage(context.Background(), pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	cells, err := r.Cells(context.Background(), covDayPG, covDayPG)
	if err != nil {
		t.Fatal(err)
	}
	var rows []covRow
	for _, c := range cells {
		if c.Dataset == ds {
			rows = append(rows, covRow{c.Keys, c.OK, c.NoValue, c.Expired, c.Missing, c.MissingKeys, c.NotApplicable, c.Partial, missedOrNil(c.MissedKeys)})
		}
	}
	if len(rows) != 1 {
		t.Fatalf("rows of %s = %+v, want one", ds, rows)
	}
	return rows[0]
}

func TestCoverageViewStates(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	c := connectAs(t, name, "")
	covExpect(t, c, "obs.series_point", "A", "B", "C")
	covPresent(t, c, "obs.series_point", "A", "present")
	covPresent(t, c, "obs.series_point", "B", "no_value")
	covRun(t, c, "r-b", "obs.series_point", "B", "done", "", "", 0)
	got := covRead(t, name, "obs.series_point")
	want := covRow{keys: 3, ok: 1, noValue: 1, missing: 1, missingKeys: []string{"C"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCoverageViewExpired(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	c := connectAs(t, name, "")
	ds := "obs.bar"
	covExpect(t, c, ds, "A", "B", "C")
	for _, k := range []string{"A", "B", "C"} {
		covPresent(t, c, ds, k, "no_value")
	}
	covRun(t, c, "r-a", ds, "A", "done", "", "expired", 0)
	covRun(t, c, "r-b", ds, "B", "failed", "retryable", "", 0)
	covRun(t, c, "r-c", ds, "C", "done", "", "", 0)
	got := covRead(t, name, ds)
	want := covRow{keys: 3, noValue: 1, expired: 2, missingKeys: []string{}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	covRun(t, c, "r-a2", ds, "A", "done", "", "", 5)
	got = covRead(t, name, ds)
	want = covRow{keys: 3, noValue: 2, expired: 1, missingKeys: []string{}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after a clean run: got %+v, want %+v", got, want)
	}
}

// covers: A2
func TestCoverageViewPartialAndMissedWindow(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	c := connectAs(t, name, "")
	ds := "obs.option_open"
	covExpect(t, c, ds, "A", "B", "C", "D")
	for _, k := range []string{"A", "B", "C", "D"} {
		covPresent(t, c, ds, k, "no_value")
	}
	covRun(t, c, "r-a", ds, "A", "done", "", "partial", 0)
	covRun(t, c, "r-b", ds, "B", "done", "", "expired", 0)
	covRun(t, c, "r-c", ds, "C", "done", "", "missed_window", 0)
	covRun(t, c, "r-d", ds, "D", "done", "", "", 0)
	got := covRead(t, name, ds)
	want := covRow{keys: 4, noValue: 2, expired: 1, partial: 1, missingKeys: []string{}, missedKeys: []string{"C"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCoverageViewAsPagesRole(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	pages := connectAs(t, name, "ot_ro_pages")
	rows, err := pages.Query(context.Background(), `SELECT session_day, dataset_id, keys, ok, no_value, expired, missing, missing_keys FROM rd.coverage_day_r1`)
	if err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	mustFail(t, pages, `SELECT 1 FROM ops.capture_present`)
}

func TestCoverageDown(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	raw, err := os.ReadFile("../../../migrations/0051_coverage_view.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("0051 has no Down section")
	}
	c := connectAs(t, name, "")
	covExec(t, c, down)
	var n int
	if err := c.QueryRow(context.Background(), `SELECT count(*) FROM pg_views WHERE schemaname = 'rd' AND viewname = 'coverage_day_r1'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal(fmt.Sprintf("view still present after Down: %d", n))
	}
}

func covExpectDay(t *testing.T, c *pgx.Conn, day, ds, key string) {
	t.Helper()
	covExec(t, c, `INSERT INTO ops.capture_expected_key VALUES ($1, 'plan', $2, $3)`, day, ds, key)
}

func covReadDay(t *testing.T, name, day, ds string) covRow {
	t.Helper()
	r, err := OpenCoverage(context.Background(), pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	cells, err := r.Cells(context.Background(), contractsDay(day), contractsDay(day))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cells {
		if c.Dataset == ds {
			return covRow{c.Keys, c.OK, c.NoValue, c.Expired, c.Missing, c.MissingKeys, c.NotApplicable, c.Partial, missedOrNil(c.MissedKeys)}
		}
	}
	t.Fatalf("no row of %s on %s", ds, day)
	return covRow{}
}

// Days before the first present day of a key are not applicable; a real gap after it stays missing.
func TestCoverageViewBeforeEnable(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	c := connectAs(t, name, "")
	ds := "candidates.option_candidate"
	// edinet:1 was enabled on 11-12; it was backfilled into 11-10 and 11-11 and never present there.
	// cik:2 is old: present on 11-10, a real gap on 11-11.
	for _, d := range []string{"2026-11-10", "2026-11-11", "2026-11-12", "2026-11-13"} {
		covExpectDay(t, c, d, ds, "edinet:1")
		covExpectDay(t, c, d, ds, "cik:2")
	}
	covExec(t, c, `INSERT INTO ops.capture_present VALUES ('2026-11-12', $1, 'edinet:1', 'present')`, ds)
	covExec(t, c, `INSERT INTO ops.capture_present VALUES ('2026-11-10', $1, 'cik:2', 'present')`, ds)
	covExec(t, c, `INSERT INTO ops.capture_present VALUES ('2026-11-12', $1, 'cik:2', 'present')`, ds)

	// before the enable day: edinet:1 is n/a, cik:2 is ok.
	got := covReadDay(t, name, "2026-11-10", ds)
	want := covRow{keys: 1, ok: 1, missingKeys: []string{}, notApplicable: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("11-10 got %+v, want %+v", got, want)
	}
	// 11-11: edinet:1 n/a; cik:2 is a real gap.
	got = covReadDay(t, name, "2026-11-11", ds)
	want = covRow{keys: 1, missing: 1, missingKeys: []string{"cik:2"}, notApplicable: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("11-11 got %+v, want %+v", got, want)
	}
	// after enable: edinet:1 missing on 11-13 is a gap again.
	got = covReadDay(t, name, "2026-11-13", ds)
	want = covRow{keys: 2, missing: 2, missingKeys: []string{"cik:2", "edinet:1"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("11-13 got %+v, want %+v", got, want)
	}
}

// A day whose keys are all not applicable keeps its row with keys = 0.
func TestCoverageViewAllNotApplicable(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	c := connectAs(t, name, "")
	ds := "candidates.option_candidate"
	covExpectDay(t, c, "2026-11-10", ds, "edinet:1")
	covExec(t, c, `INSERT INTO ops.capture_expected_key VALUES ('2026-11-12', 'plan', $1, 'edinet:1')`, ds)
	covExec(t, c, `INSERT INTO ops.capture_present VALUES ('2026-11-12', $1, 'edinet:1', 'present')`, ds)
	got := covReadDay(t, name, "2026-11-10", ds)
	want := covRow{missingKeys: []string{}, notApplicable: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// A key never present has no enable day and stays missing.
func TestCoverageViewNeverPresentStaysMissing(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	c := connectAs(t, name, "")
	covExpect(t, c, "obs.series_point", "N")
	got := covRead(t, name, "obs.series_point")
	want := covRow{keys: 1, missing: 1, missingKeys: []string{"N"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

// missedOrNil is nil for an empty list, so a covRow that names no missed keys stays unset.
func missedOrNil(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	return keys
}

// covers: A2
func TestCoverageViewWindowPassedUnfillable(t *testing.T) {
	t.Parallel()
	name := newCoverageDatabase(t)
	c := connectAs(t, name, "")
	ds := "obs.option_open"
	covExpect(t, c, ds, "A", "B", "C")
	for _, k := range []string{"A", "B"} {
		covPresent(t, c, ds, k, "no_value")
	}
	covRun(t, c, "r-a", ds, "A", "done", "", "window_passed", 0)
	covRun(t, c, "r-b", ds, "B", "done", "", "outage", 0)
	r, err := OpenCoverage(context.Background(), pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	cells, err := r.Cells(context.Background(), covDayPG, covDayPG)
	if err != nil {
		t.Fatal(err)
	}
	for _, cell := range cells {
		if cell.Dataset != ds {
			continue
		}
		if cell.Keys != 3 || cell.Unfillable != 2 || cell.Missing != 1 || cell.NoValue != 0 ||
			!reflect.DeepEqual(cell.UnfillableKeys, []string{"A", "B"}) || !reflect.DeepEqual(cell.MissingKeys, []string{"C"}) {
			t.Fatalf("cell = %+v, want keys 3, unfillable 2 (A, B), missing 1 (C)", cell)
		}
		return
	}
	t.Fatal("no cell for " + ds)
}
