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

const seedFile = "0103_seed_source_identifiers.sql"

// seedDB migrates a scratch database to 0102 and returns a connection to it as the owner of the schemas.
func seedDB(t *testing.T) (context.Context, *pgx.Conn) {
	t.Helper()
	pgtest.RequireTimescale(t)
	var before []string
	for _, f := range migrationFiles(t) {
		if f < seedFile {
			before = append(before, f)
		}
	}
	ctx := context.Background()
	name := pgtest.NewDatabase(t, pgtest.RolesForMigrations(t, before...))
	migrateUpTo(ctx, t, name, 102)
	c := pgtest.ConnAs(t, name)
	return ctx, c
}

// runSeed executes the Up section of 0103.
func runSeed(ctx context.Context, t *testing.T, c *pgx.Conn) {
	t.Helper()
	dir, err := pgtest.MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, seedFile))
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	if _, err := c.Exec(ctx, strings.Replace(up, "-- +goose Up", "", 1)); err != nil {
		t.Fatalf("apply %s: %v", seedFile, err)
	}
}

func addStock(ctx context.Context, t *testing.T, c *pgx.Conn, symbol string) int64 {
	t.Helper()
	var id int64
	err := c.QueryRow(ctx, `INSERT INTO master.instrument (instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at, symbol)
		VALUES ('stock', $1, 'JPY', 'XTKS', 'XTKS', 'active', 1, 100, now(), $1) RETURNING instrument_id`, symbol).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func addBar(ctx context.Context, t *testing.T, c *pgx.Conn, id int64) {
	t.Helper()
	_, err := c.Exec(ctx, `INSERT INTO obs.price_bar (instrument_id, session_day, basis, adjust_epoch, open, high, low, close, currency, source, received_at)
		VALUES ($1, '2026-12-01', 'trades', 1, '1', '1', '1', '1', 'JPY', 'yfinance', now())`, id)
	if err != nil {
		t.Fatal(err)
	}
}

func yfinanceHolders(ctx context.Context, t *testing.T, c *pgx.Conn, value string) []int64 {
	t.Helper()
	rows, err := c.Query(ctx, `SELECT instrument_id FROM master.instrument_identifier
		WHERE scheme = 'sym_yfinance' AND value = $1 AND valid_to IS NULL ORDER BY instrument_id`, value)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// covers: A1
func TestSeedSourceIdentifiersDuplicateSymbol(t *testing.T) {
	ctx, c := seedDB(t)
	addStock(ctx, t, c, "4063")
	addStock(ctx, t, c, "4063")
	runSeed(ctx, t, c)
	if got := yfinanceHolders(ctx, t, c, "4063"); len(got) != 1 {
		t.Fatalf("current sym_yfinance rows for 4063 = %v, want exactly one", got)
	}
}

// covers: A2
func TestSeedSourceIdentifiersPicksInstrumentWithBars(t *testing.T) {
	ctx, c := seedDB(t)
	addStock(ctx, t, c, "2406")
	withBars := addStock(ctx, t, c, "2406")
	addStock(ctx, t, c, "2406")
	addBar(ctx, t, c, withBars)
	// the one with bars is not the largest id, so the tie-break on id cannot explain the choice
	runSeed(ctx, t, c)
	got := yfinanceHolders(ctx, t, c, "2406")
	if len(got) != 1 || got[0] != withBars {
		t.Fatalf("sym_yfinance holder = %v, want [%d]", got, withBars)
	}
}

// covers: A3
func TestSeedSourceIdentifiersIdempotent(t *testing.T) {
	ctx, c := seedDB(t)
	addStock(ctx, t, c, "4063")
	addStock(ctx, t, c, "4063")
	addStock(ctx, t, c, "7203")
	runSeed(ctx, t, c)
	var before, after int
	count := `SELECT count(*) FROM master.instrument_identifier`
	if err := c.QueryRow(ctx, count).Scan(&before); err != nil {
		t.Fatal(err)
	}
	runSeed(ctx, t, c)
	if err := c.QueryRow(ctx, count).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("identifier rows %d after the second run, %d after the first", after, before)
	}
}
