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

const mergeFile = "0105_merge_duplicate_stock_instrument.sql"

// mergeDB migrates a scratch database to 0104 and returns a connection as the owner of the schemas.
func mergeDB(t *testing.T) (context.Context, *pgx.Conn) {
	t.Helper()
	pgtest.RequireTimescale(t)
	var before []string
	for _, f := range migrationFiles(t) {
		if f < mergeFile {
			before = append(before, f)
		}
	}
	ctx := context.Background()
	name := pgtest.NewDatabase(t, pgtest.RolesForMigrations(t, before...))
	migrateUpTo(ctx, t, name, 104)
	return ctx, pgtest.ConnAs(t, name)
}

func runMerge(ctx context.Context, t *testing.T, c *pgx.Conn) {
	t.Helper()
	dir, err := pgtest.MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, mergeFile))
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatalf("apply %s: %v", mergeFile, err)
	}
}

func mustExec(ctx context.Context, t *testing.T, c *pgx.Conn, q string, args ...any) {
	t.Helper()
	if _, err := c.Exec(ctx, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func mustCount(ctx context.Context, t *testing.T, c *pgx.Conn, q string, args ...any) int {
	t.Helper()
	var n int
	if err := c.QueryRow(ctx, q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

func addStockSide(ctx context.Context, t *testing.T, c *pgx.Conn, id int64) {
	t.Helper()
	mustExec(ctx, t, c, `INSERT INTO master.stock (instrument_id, name, market) VALUES ($1, 'Shin-Etsu', 'JP')`, id)
}

func addDayBar(ctx context.Context, t *testing.T, c *pgx.Conn, id int64, day, source, close string) {
	t.Helper()
	mustExec(ctx, t, c, `INSERT INTO obs.price_bar (instrument_id, session_day, basis, adjust_epoch, open, high, low, close, currency, source, received_at)
		VALUES ($1, $2, 'trades', 1, '1', '1', '1', $4, 'JPY', $3, now())`, id, day, source, close)
}

func addIdent(ctx context.Context, t *testing.T, c *pgx.Conn, id int64, scheme, value string) {
	t.Helper()
	mustExec(ctx, t, c, `INSERT INTO master.instrument_identifier (instrument_id, scheme, value, valid_from) VALUES ($1, $2, $3, now())`, id, scheme, value)
}

// dupSetup builds the production shape: 2406-like (sym_yfinance, yfinance bars to 12-15) and 2407-like (the IBKR con_id,
// ibkr bars, a yfinance bar of the same day as the other).
func dupSetup(ctx context.Context, t *testing.T, c *pgx.Conn) (keep, other int64) {
	t.Helper()
	keep = addStock(ctx, t, c, "4063")
	other = addStock(ctx, t, c, "4063")
	addStockSide(ctx, t, c, keep)
	addStockSide(ctx, t, c, other)
	addIdent(ctx, t, c, keep, "sym_yfinance", "4063")
	addIdent(ctx, t, c, other, "ibkr_conid", "13905438")
	addDayBar(ctx, t, c, keep, "2026-12-10", "yfinance", "2")
	addDayBar(ctx, t, c, keep, "2026-12-15", "yfinance", "2")
	addDayBar(ctx, t, c, other, "2026-12-10", "ibkr", "3")
	addDayBar(ctx, t, c, other, "2026-12-11", "ibkr", "3")
	return keep, other
}

// covers: A1
func TestMergeDuplicateStockInstrument(t *testing.T) {
	ctx, c := mergeDB(t)
	keep, other := dupSetup(ctx, t, c)
	runMerge(ctx, t, c)

	var ids []int64
	rows, err := c.Query(ctx, `SELECT instrument_id FROM master.instrument WHERE symbol = '4063' AND instrument_type = 'stock'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 1 {
		t.Fatalf("4063 instruments = %v, want one", ids)
	}
	if ids[0] != other {
		t.Fatalf("kept %d, want %d (holds ibkr_conid 13905438)", ids[0], other)
	}
	q := `SELECT count(*) FROM obs.price_bar WHERE instrument_id = $1`
	if n := mustCount(ctx, t, c, q, other); n != 3 {
		t.Fatalf("bars of the kept instrument = %d, want 3 (12-10, 12-11, 12-15)", n)
	}
	if n := mustCount(ctx, t, c, `SELECT count(*) FROM obs.price_bar WHERE instrument_id = $1`, keep); n != 0 {
		t.Fatalf("bars left on the merged instrument = %d", n)
	}
	if n := mustCount(ctx, t, c, `SELECT count(*) FROM obs.price_bar WHERE session_day = '2026-12-10' AND source = 'ibkr'`); n != 1 {
		t.Fatalf("ibkr bar of the shared day = %d, want it kept", n)
	}
	for _, scheme := range []string{"sym_yfinance", "ibkr_conid"} {
		n := mustCount(ctx, t, c, `SELECT count(*) FROM master.instrument_identifier WHERE instrument_id = $1 AND scheme = $2 AND valid_to IS NULL`, other, scheme)
		if n != 1 {
			t.Fatalf("current %s rows of the kept instrument = %d, want 1", scheme, n)
		}
	}
	if n := mustCount(ctx, t, c, `SELECT count(*) FROM master.stock WHERE instrument_id = $1`, keep); n != 0 {
		t.Fatalf("stock row of the merged instrument left")
	}
}

// covers: A2
func TestStockSymbolUnique(t *testing.T) {
	ctx, c := mergeDB(t)
	dupSetup(ctx, t, c)
	runMerge(ctx, t, c)
	ins := `INSERT INTO master.instrument (instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at, symbol)
		VALUES ($1, 'x', $2, 'XTKS', 'XTKS', 'active', 1, 100, now(), $3)`
	if _, err := c.Exec(ctx, ins, "stock", "JPY", "4063"); err == nil {
		t.Fatal("second JPY stock 4063 accepted")
	}
	if _, err := c.Exec(ctx, ins, "etf", "JPY", "4063"); err == nil {
		t.Fatal("JPY etf 4063 beside the stock accepted")
	}
	if _, err := c.Exec(ctx, ins, "stock", "USD", "4063"); err != nil {
		t.Fatalf("same symbol in another currency rejected: %v", err)
	}
}

// covers: A3
func TestMergeDuplicateStockIdempotent(t *testing.T) {
	ctx, c := mergeDB(t)
	dupSetup(ctx, t, c)
	mustExec(ctx, t, c, `INSERT INTO settings.underlying (name_key, symbol, market, kind, exchange, currency, con_id, status) VALUES ('JP:4063', '4063', 'JP', 'stock', 'TSEJ', 'JPY', 13905438, 'active')`)
	counts := func() [4]int {
		return [4]int{
			mustCount(ctx, t, c, `SELECT count(*) FROM master.instrument`),
			mustCount(ctx, t, c, `SELECT count(*) FROM obs.price_bar`),
			mustCount(ctx, t, c, `SELECT count(*) FROM master.instrument_identifier`),
			mustCount(ctx, t, c, `SELECT count(*) FROM settings.underlying`),
		}
	}
	under := counts()[3]
	runMerge(ctx, t, c)
	first := counts()
	runMerge(ctx, t, c)
	if second := counts(); second != first {
		t.Fatalf("counts after the second run %v, after the first %v", second, first)
	}
	if first[3] != under {
		t.Fatalf("settings.underlying rows %d, were %d", first[3], under)
	}
}
