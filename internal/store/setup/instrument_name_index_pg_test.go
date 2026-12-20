//go:build pg

package setup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const instrumentNameIndex = "instrument_type_name"

// instrumentIndexes is the names of the indexes of master.instrument whose first two columns are instrument_type and name.
const instrumentIndexes = `SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
	WHERE i.indrelid = 'master.instrument'::regclass AND c.relname = '` + instrumentNameIndex + `'
	AND i.indkey[0] = (SELECT attnum FROM pg_attribute WHERE attrelid = 'master.instrument'::regclass AND attname = 'instrument_type')
	AND i.indkey[1] = (SELECT attnum FROM pg_attribute WHERE attrelid = 'master.instrument'::regclass AND attname = 'name')`

func migratedInstrumentDB(t *testing.T) (scratch, *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	s := newScratch(t, true)
	if err := migrateLocked(ctx, t, s.openAs(t, testPassword), os.DirFS(migrationsDir), quietLog()); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	c, err := pgx.Connect(ctx, adminDSN(t, s.db))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	return s, c
}

// covers: A1
func TestInstrumentNameIndexExistsPG(t *testing.T) {
	t.Parallel()
	s, _ := migratedInstrumentDB(t)
	if n := s.count(t, instrumentIndexes); n != 1 {
		t.Fatalf("index %s on (instrument_type, name) of master.instrument: %d, want 1", instrumentNameIndex, n)
	}
}

// covers: A2
func TestInstrumentByNameUsesIndexPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, c := migratedInstrumentDB(t)
	for _, q := range []string{
		`INSERT INTO master.instrument (instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at)
		 SELECT 'option', 'OPT ' || g, 'USD', 'XNYS', 'cal', 'active', 0.01, 1, now() FROM generate_series(1, 60000) g`,
		`INSERT INTO master.instrument (instrument_type, name, currency, mic, calendar_id, status, price_increment, lot_size, recorded_at)
		 SELECT t, t || ' ' || g, 'USD', 'XNYS', 'cal', 'active', 0.01, 1, now() FROM unnest(ARRAY['stock', 'index']) t, generate_series(1, 50) g`,
		`ANALYZE master.instrument`,
	} {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`SELECT * FROM rd.instrument_r1 WHERE instrument_type = 'stock' AND name IN ('stock 1', 'stock 2')`,
		`SELECT * FROM rd.instrument_r1 WHERE instrument_type = 'index' AND name IN ('index 1', 'index 2')`,
		`SELECT * FROM rd.stock_id_r1 WHERE instrument_type = 'stock' AND name IN ('stock 1', 'stock 2')`,
	} {
		rows, err := c.Query(ctx, `EXPLAIN `+q)
		if err != nil {
			t.Fatal(err)
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			plan.WriteString(line + "\n")
		}
		rows.Close()
		if p := plan.String(); strings.Contains(p, "Seq Scan on instrument") || !strings.Contains(p, "Index") {
			t.Errorf("%s\nplan scans the table:\n%s", q, p)
		}
	}
}

// covers: A3
func TestInstrumentNameIndexDownPG(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, c := migratedInstrumentDB(t)
	before := s.count(t, `SELECT count(*) FROM pg_indexes WHERE schemaname = 'master' AND tablename = 'instrument'`)
	raw, err := os.ReadFile(filepath.Join(migrationsDir, "0112_instrument_name_index.sql"))
	if err != nil {
		t.Fatal(err)
	}
	_, down, ok := strings.Cut(string(raw), "-- +goose Down")
	if !ok {
		t.Fatal("no Down section")
	}
	if _, err := c.Exec(ctx, down); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := s.count(t, instrumentIndexes); n != 0 {
		t.Errorf("index %s remains", instrumentNameIndex)
	}
	if after := s.count(t, `SELECT count(*) FROM pg_indexes WHERE schemaname = 'master' AND tablename = 'instrument'`); after != before-1 {
		t.Errorf("master.instrument has %d indexes after Down, want %d", after, before-1)
	}
}
