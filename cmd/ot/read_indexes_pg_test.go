//go:build pg

package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

const readIndexesFile = "0111_read_indexes.sql"

func readIndexesDB(t *testing.T) (context.Context, *pgx.Conn) {
	t.Helper()
	pgtest.RequireTimescale(t)
	ctx := context.Background()
	name := pgtest.NewDatabase(t, pgtest.RolesForMigrations(t, migrationFiles(t)...))
	migrateUpTo(ctx, t, name, 0)
	return ctx, pgtest.ConnAs(t, name)
}

// indexOn reports whether table has a non-unique index whose key columns are exactly cols, in order.
func indexOn(ctx context.Context, t *testing.T, c *pgx.Conn, table, cols string) bool {
	t.Helper()
	var n int
	err := c.QueryRow(ctx, `
SELECT count(*) FROM (
  SELECT i.indexrelid, string_agg(a.attname, ',' ORDER BY k.ord) AS cols
  FROM pg_index i
  CROSS JOIN LATERAL unnest(i.indkey::int2[]) WITH ORDINALITY AS k(attnum, ord)
  JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum
  WHERE i.indrelid = $1::regclass AND NOT i.indisunique
  GROUP BY i.indexrelid) s WHERE cols = $2`, table, cols).Scan(&n)
	if err != nil {
		t.Fatalf("index lookup on %s: %v", table, err)
	}
	return n > 0
}

func seedOptionEod(ctx context.Context, t *testing.T, c *pgx.Conn) {
	t.Helper()
	mustExec(ctx, t, c, `
INSERT INTO master.instrument (instrument_id, instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at)
OVERRIDING SYSTEM VALUE
SELECT id, 'stock', 'i' || id, 'USD', 'XNAS', 'XNAS', 'active', 0.01, 1, now()
FROM (SELECT 100000 + u AS id FROM generate_series(1, 20) u
      UNION ALL SELECT 200000 + u * 1000 + i FROM generate_series(1, 20) u CROSS JOIN generate_series(1, 40) i) x`)
	mustExec(ctx, t, c, `
INSERT INTO obs.option_eod (session_day, capture_id, instrument_id, underlying_id, generation, market_data_type,
  received_at, status, currency, snapshot_kind, underlying_ccy)
SELECT d::date, gen_random_uuid(), 200000 + u * 1000 + i, 100000 + u, 1, 1, d, 1, 'USD', 'eod', 'USD'
FROM generate_series(1, 20) u
CROSS JOIN generate_series(1, 40) i
CROSS JOIN generate_series(timestamptz '2026-12-01', timestamptz '2026-12-10', interval '1 day') d`)
}

// covers: A1
func TestReadIndexesExistPG(t *testing.T) {
	ctx, c := readIndexesDB(t)
	seedOptionEod(ctx, t, c)
	if !indexOn(ctx, t, c, "obs.option_eod", "underlying_id,session_day") {
		t.Error("obs.option_eod has no (underlying_id, session_day) index")
	}
	rows, err := c.Query(ctx, `SELECT format('%I.%I', chunk_schema, chunk_name) FROM timescaledb_information.chunks WHERE hypertable_schema = 'obs' AND hypertable_name = 'option_eod'`)
	if err != nil {
		t.Fatal(err)
	}
	chunks, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(chunks) == 0 {
		t.Fatalf("chunks of obs.option_eod: %v %v", chunks, err)
	}
	for _, ch := range chunks {
		if !indexOn(ctx, t, c, ch, "underlying_id,session_day") {
			t.Errorf("chunk %s has no (underlying_id, session_day) index", ch)
		}
	}
	if !indexOn(ctx, t, c, "account.position", "alias,session_day") {
		t.Error("account.position has no (alias, session_day) index")
	}
}

// covers: A2
func TestOptionEodReadUsesUnderlyingIndexPG(t *testing.T) {
	ctx, c := readIndexesDB(t)
	seedOptionEod(ctx, t, c)
	mustExec(ctx, t, c, `ANALYZE obs.option_eod`)
	rows, err := c.Query(ctx, `EXPLAIN SELECT * FROM rd.option_eod_r1 WHERE underlying_id = 100007 AND session_day BETWEEN '2026-12-02' AND '2026-12-09'`)
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	plan := strings.Join(lines, "\n")
	if !strings.Contains(plan, "underlying_day") && !strings.Contains(plan, "underlying_id_session_day") {
		t.Errorf("plan does not use the (underlying_id, session_day) index:\n%s", plan)
	}
}

// covers: A3
func TestReadIndexesDownPG(t *testing.T) {
	ctx, c := readIndexesDB(t)
	seedOptionEod(ctx, t, c)
	count := func() int {
		return mustCount(ctx, t, c, `SELECT count(*) FROM pg_indexes WHERE (schemaname = 'account' AND tablename = 'position') OR tablename = 'option_eod' OR tablename LIKE '\_hyper\_%'`)
	}
	withIdx := count()
	dir, err := pgtest.MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, readIndexesFile))
	if err != nil {
		t.Fatal(err)
	}
	_, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	mustExec(ctx, t, c, down)
	if indexOn(ctx, t, c, "obs.option_eod", "underlying_id,session_day") || indexOn(ctx, t, c, "account.position", "alias,session_day") {
		t.Error("Down left a new index behind")
	}
	// One index on the hypertable, one per chunk and one on account.position are gone; nothing else.
	chunks := mustCount(ctx, t, c, `SELECT count(*) FROM timescaledb_information.chunks WHERE hypertable_name = 'option_eod'`)
	if got, want := count(), withIdx-chunks-2; got != want {
		t.Errorf("indexes after Down = %d, want %d", got, want)
	}
}
