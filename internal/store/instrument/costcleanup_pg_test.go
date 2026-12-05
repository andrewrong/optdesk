//go:build pg

package instrument

import (
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

const costCleanupFile = "0088_cost_special_dividend_cleanup.sql"

// costDay rows are seeded for each option on these days; the window of the cleanup is 2026-11-24 to 2026-12-04.
var costDays = []string{"2026-11-20", "2026-11-23", "2026-11-24", "2026-11-30", "2026-12-04", "2026-12-05"}

func inWindow(day string) bool { return day >= "2026-11-24" && day <= "2026-12-04" }

// costFixture is a database with the real tables the cleanup touches and four options seeded with rows on every day
// of costDays: affected (COST, bound before the ex day, expires after it), lateBound (COST, bound 11-25),
// expired (COST, expires 11-20) and other (SPY, same dates as affected).
type costFixture struct {
	name                                string
	affected, lateBound, expired, other int64
	under                               int64
}

var costTables = []string{"obs.option_open", "obs.option_eod", "obs.option_day", "obs.quote_snapshot",
	"plan.option_open_item", "candidates.option_candidate"}

func newCostFixture(t *testing.T) costFixture {
	t.Helper()
	name := newDatabase(t)
	c := connectAs(t, name, "")
	ctx := context.Background()
	if _, err := c.Exec(ctx, `DO $$ BEGIN CREATE ROLE ot_w_candidate; EXCEPTION WHEN duplicate_object OR unique_violation THEN NULL; END $$`); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"0009_master_option_terms.sql", "0010_instrument_names_view.sql", "0011_option_terms_writer.sql",
		"0018_candidates.sql", "0027_candidate_settings_version.sql", "0029_option_open.sql", "0030_option_open_plan.sql",
		"0047_option_captures.sql", "0061_candidate_currency.sql", "0082_identifier_conid_recheck.sql",
		"0084_option_listing_reconcile.sql"} {
		applyMigration(t, pgtest.ConnURL(t, name, ""), f)
	}
	f := costFixture{name: name}
	f.under = addInstrument(t, c, "stock", "COST", "COST")
	f.affected = addCostOption(t, c, f.under, "COST  261218C01000000", "100", "2026-10-01T14:00:00Z", "2026-12-18")
	f.lateBound = addCostOption(t, c, f.under, "COST  261218C01010000", "101", "2026-11-25T14:00:00Z", "2026-12-18")
	f.expired = addCostOption(t, c, f.under, "COST  261120C01020000", "102", "2026-10-01T14:00:00Z", "2026-11-20")
	f.other = addCostOption(t, c, f.under, "SPY   261218C00450000", "103", "2026-10-01T14:00:00Z", "2026-12-18")
	for _, id := range []int64{f.affected, f.lateBound, f.expired, f.other} {
		for _, day := range costDays {
			seedDay(t, c, f.under, id, day)
		}
	}
	return f
}

func addInstrument(t *testing.T, c *pgx.Conn, typ, name, symbol string) int64 {
	t.Helper()
	var id int64
	err := c.QueryRow(context.Background(), `INSERT INTO master.instrument (instrument_type, name, currency, mic, calendar_id, status,
  price_increment, lot_size, recorded_at, symbol) VALUES ($1, $2, 'USD', 'XNAS', 'XNYS', 'active', 0.01, 100, now(), $3)
RETURNING instrument_id`, typ, name, symbol).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addCostOption(t *testing.T, c *pgx.Conn, under int64, osi, conid, boundAt, expiry string) int64 {
	t.Helper()
	ctx := context.Background()
	id := addInstrument(t, c, "option", osi, osi)
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from) VALUES ($1, 'ibkr_conid', $2, $3::timestamptz)`, []any{id, conid, boundAt}},
		{`INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from) VALUES ($1, 'osi', $2, $3::timestamptz)`, []any{id, osi, boundAt}},
		{`INSERT INTO master.option_terms (instrument_id, "right", strike, strike_currency, multiplier, expiration_date, exercise_style,
  settlement_type, valid_from) VALUES ($1, 'C', 1000, 'USD', 100, $2::date, 'american', 'physical', $3::timestamptz)`, []any{id, expiry, boundAt}},
		{`INSERT INTO master.option_contract (instrument_id, underlying_id, currency, exchange, trading_class, multiplier, expiry, strike, "right")
  VALUES ($1, $2, 'USD', 'SMART', 'COST', 100, $3::date, $4, 'C')`, []any{id, under, expiry, fmt.Sprint(1000 + id)}},
		{`INSERT INTO master.option_capture_exclusion (instrument_id, from_session_day, reason) VALUES ($1, '2026-11-24', 'terms changed')`, []any{id}},
	} {
		if _, err := c.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
	}
	return id
}

func seedDay(t *testing.T, c *pgx.Conn, under, id int64, day string) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO obs.option_open (session_day, capture_id, slot, instrument_id, underlying_id, plan_id, generation, market_data_type,
  requested_at, received_at, connection_generation, status, skew, outside_band, currency, underlying_ccy)
  VALUES ($1::date, gen_random_uuid(), '0930', $2, $3, gen_random_uuid(), 1, 1, now(), now(), 1, 1, false, false, 'USD', 'USD')`,
		`INSERT INTO obs.option_eod (session_day, capture_id, instrument_id, underlying_id, generation, market_data_type, received_at,
  status, currency, snapshot_kind, underlying_ccy) VALUES ($1::date, gen_random_uuid(), $2, $3, 1, 1, now(), 1, 'USD', 'eod', 'USD')`,
		`INSERT INTO obs.option_day (instrument_id, session_day, underlying_id, source, received_at, status, currency, underlying_ccy)
  VALUES ($2, $1::date, $3, 'option_eod', now(), 1, 'USD', 'USD')`,
		`INSERT INTO obs.quote_snapshot (session_day, capture_id, slot, instrument_id, received_at, generation, market_data_type, status, currency)
  SELECT $1::date, gen_random_uuid(), '0930', $2, now(), 1, 1, 1, 'USD' WHERE $3::bigint IS NOT NULL`,
		`INSERT INTO plan.option_open_item (session_day, slot, plan_id, instrument_id, underlying_id, planned_at, class, deferred, rank,
  planned_spot, sigma, sigma_source) VALUES ($1::date, '0930', gen_random_uuid(), $2, $3, now(), 'puts', false, 0, 1, 1, 'default')`,
		`INSERT INTO candidates.option_candidate (session_day, run_id, kind, instrument_id, alias, rule_version, issuer, underlying_id, expiry,
  dte, option_right, strike, multiplier, bid_eod, break_even, status, gates, marks, fits, earnings_state, computed_at)
  VALUES ($1::date, 'r', 'short_put', $2, 'a', 'v1', 'COST', $3, '2026-12-18', 20, 'put', '1000', 100, '1', '1', 'ok', '[]', '[]', '[]', 'none', now())`,
	} {
		if _, err := c.Exec(ctx, q, day, id, under); err != nil {
			t.Fatalf("seed %s: %v", q, err)
		}
	}
}

func (f costFixture) migrate(t *testing.T) {
	t.Helper()
	applyMigration(t, pgtest.ConnURL(t, f.name, ""), costCleanupFile)
}

func countWhere(t *testing.T, c *pgx.Conn, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := c.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func rowCount(t *testing.T, c *pgx.Conn, table string, id int64, day string) int {
	t.Helper()
	return countWhere(t, c, `SELECT count(*) FROM `+table+` WHERE instrument_id = $1 AND session_day = $2::date`, id, day)
}

func totalRows(t *testing.T, c *pgx.Conn) int {
	t.Helper()
	n := 0
	for _, tb := range append([]string{"master.option_contract", "master.instrument_identifier", "master.option_capture_exclusion",
		"master.instrument", "master.option_terms"}, costTables...) {
		n += countWhere(t, c, `SELECT count(*) FROM `+tb)
	}
	return n
}

func TestCostCleanupDeletesCaptureRowsInWindow(t *testing.T) { // covers: A1
	f := newCostFixture(t)
	c := connectAs(t, f.name, "")
	f.migrate(t)
	for _, tb := range costTables[:4] {
		for _, day := range costDays {
			want := 1
			if inWindow(day) {
				want = 0
			}
			if got := rowCount(t, c, tb, f.affected, day); got != want {
				t.Errorf("%s %s: %d rows, want %d", tb, day, got, want)
			}
		}
	}
}

func TestCostCleanupDeletesPlanAndCandidateRows(t *testing.T) { // covers: A2
	f := newCostFixture(t)
	c := connectAs(t, f.name, "")
	f.migrate(t)
	for _, tb := range costTables[4:] {
		for _, day := range costDays {
			want := 1
			if inWindow(day) {
				want = 0
			}
			if got := rowCount(t, c, tb, f.affected, day); got != want {
				t.Errorf("%s %s: %d rows, want %d", tb, day, got, want)
			}
		}
	}
}

func TestCostCleanupRemovesBindingsAndClosesTerms(t *testing.T) { // covers: A3
	f := newCostFixture(t)
	c := connectAs(t, f.name, "")
	f.migrate(t)
	for q, want := range map[string]int{
		`SELECT count(*) FROM master.option_contract WHERE instrument_id = $1`:                       0,
		`SELECT count(*) FROM master.instrument_identifier WHERE instrument_id = $1`:                 0,
		`SELECT count(*) FROM master.option_capture_exclusion WHERE instrument_id = $1`:              0,
		`SELECT count(*) FROM master.instrument WHERE instrument_id = $1`:                            1,
		`SELECT count(*) FROM master.option_terms WHERE instrument_id = $1`:                          1,
		`SELECT count(*) FROM master.option_terms WHERE instrument_id = $1 AND valid_to IS NOT NULL`: 1,
	} {
		if got := countWhere(t, c, q, f.affected); got != want {
			t.Errorf("%s: %d, want %d", q, got, want)
		}
	}
}

func TestCostCleanupKeepsEverythingElse(t *testing.T) { // covers: A4
	f := newCostFixture(t)
	c := connectAs(t, f.name, "")
	f.migrate(t)
	for _, id := range []int64{f.lateBound, f.expired, f.other} {
		for _, tb := range costTables {
			if got := countWhere(t, c, `SELECT count(*) FROM `+tb+` WHERE instrument_id = $1`, id); got != len(costDays) {
				t.Errorf("%s of %d: %d rows, want %d", tb, id, got, len(costDays))
			}
		}
		for tb, want := range map[string]int{"master.option_contract": 1, "master.option_capture_exclusion": 1, "master.instrument_identifier": 2} {
			if got := countWhere(t, c, `SELECT count(*) FROM `+tb+` WHERE instrument_id = $1`, id); got != want {
				t.Errorf("%s of %d: %d rows, want %d", tb, id, got, want)
			}
		}
		if got := countWhere(t, c, `SELECT count(*) FROM master.option_terms WHERE instrument_id = $1 AND valid_to IS NULL`, id); got != 1 {
			t.Errorf("terms of %d were closed", id)
		}
	}
	// the affected option keeps its rows outside the window
	for _, tb := range costTables {
		if got := countWhere(t, c, `SELECT count(*) FROM `+tb+` WHERE instrument_id = $1`, f.affected); got != 3 {
			t.Errorf("%s of the affected option: %d rows outside the window, want 3", tb, got)
		}
	}
}

func TestCostCleanupIdempotentUnderAdminRole(t *testing.T) { // covers: A5
	f := newCostFixture(t)
	c := connectAs(t, f.name, "")
	f.migrate(t) // applyMigration connects as the admin role; a permission error fails the test
	before := totalRows(t, c)
	var closedAt string
	q := `SELECT valid_to::text FROM master.option_terms WHERE instrument_id = $1`
	if err := c.QueryRow(context.Background(), q, f.affected).Scan(&closedAt); err != nil {
		t.Fatal(err)
	}
	f.migrate(t)
	if after := totalRows(t, c); after != before {
		t.Errorf("a second run changed the row count from %d to %d", before, after)
	}
	var again string
	if err := c.QueryRow(context.Background(), q, f.affected).Scan(&again); err != nil || again != closedAt {
		t.Errorf("a second run moved valid_to from %s to %s (%v)", closedAt, again, err)
	}
}

func TestResolveAfterCostCleanupRebindsFresh(t *testing.T) { // covers: A6
	f := newCostFixture(t)
	c := connectAs(t, f.name, "")
	f.migrate(t)
	s := openMaster(t, f.name)
	key := store.Identifier{Scheme: "ibkr_conid", Value: "100"}
	osi := []store.Identifier{{Scheme: "osi", Value: "COST  261218C00970000"}}
	spec := goodSpec()
	spec.Name = "COST 261218C00970000"
	id, err := s.ResolveInstrument(context.Background(), key, spec, osi)
	if err != nil {
		t.Fatal(err)
	}
	if id == f.affected {
		t.Fatalf("the stale instrument %d was hit again", id)
	}
	if n := countWhere(t, c, `SELECT count(*) FROM master.option_terms WHERE instrument_id = $1 AND valid_to IS NULL AND strike = 970`, id); n != 1 {
		t.Fatalf("current terms with strike 970: %d, want 1", n)
	}
	if n := countWhere(t, c, `SELECT count(*) FROM master.instrument_identifier WHERE instrument_id = $1 AND scheme = 'ibkr_conid' AND value = '100'`, id); n != 1 {
		t.Fatalf("new binding rows %d, want 1", n)
	}
}
