//go:build pg

package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// wiredRead is one read a wired job performs through the role its DSN line names: open runs the production opener of
// newDeps() with the DSN of the role and calls one read method of the store.
type wiredRead struct {
	job, role string
	read      func(ctx context.Context, d deps, dsn string) error
}

const readFrom, readTo = "2026-12-01", "2026-12-04"

func wiredReads() []wiredRead {
	return []wiredRead{
		{"fred_series", "ot_w_series_fred", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openSeries(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			_, err = s.SeriesPoints(ctx, "DGS10", readFrom, readTo)
			return err
		}},
		{"compute_figures", "ot_ro_pages", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openSeries(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			_, err = s.SeriesPoints(ctx, "DGS10", readFrom, readTo)
			return err
		}},
		{"option_eod", "ot_w_option_eod", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openOptionEod(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			_, err = s.OptionEod(ctx, 1, readFrom, readTo)
			return err
		}},
		{"quote_snapshot", "ot_w_quote_snapshot", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openQuoteSnapshot(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			_, err = s.QuoteSnapshots(ctx, 1, readFrom, readTo)
			return err
		}},
		{"underlying_resolve", "ot_w_master", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openInstrument(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			_, err = s.Instruments(ctx, []int64{1})
			return err
		}},
		{"compute_figures", "ot_w_readings", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openReading(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			_, err = s.LatestReadings(ctx, "x", "stock", "SPY", readFrom, readTo)
			return err
		}},
		{"calendar_refresh", "ot_loader", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openSessionDay(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			_, err = s.SessionDays(ctx, "XNYS", readFrom, readTo)
			return err
		}},
		{"scheduler", "ot_runner", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openLedger(ctx, dsn)
			if err != nil {
				return err
			}
			if c, ok := s.(interface{ Close() error }); ok {
				defer func() { _ = c.Close() }()
			}
			if _, err = s.Present(ctx, readFrom); err != nil {
				return err
			}
			if _, err = s.Runs(ctx, readFrom); err != nil {
				return err
			}
			_, err = s.Cursor(ctx)
			return err
		}},
		{"bars_refresh", "ot_w_bar", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openBar(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			if _, err = s.PriceBars(ctx, 1, "trades", readFrom, readTo); err != nil {
				return err
			}
			_, err = s.FxRates(ctx, "JPYUSD", readFrom, readTo)
			return err
		}},
		{"account_capture", "ot_w_account", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openAccount(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			if _, err = s.Positions(ctx, "main", readFrom); err != nil {
				return err
			}
			if _, err = s.Values(ctx, "main", readFrom); err != nil {
				return err
			}
			_, err = s.Executions(ctx, "main", readFrom, readTo)
			return err
		}},
		{"option_ledger", "ot_w_optionledger", func(ctx context.Context, d deps, dsn string) error {
			s, err := d.openOptionLedgerStore(ctx, dsn)
			if err != nil {
				return err
			}
			defer func() { _ = s.Close() }()
			if _, err = s.FlexTradeRows(ctx, "main"); err != nil {
				return err
			}
			_, err = s.StoredAliases(ctx)
			return err
		}},
	}
}

// migrateAll applies every migration of migrations/ to the scratch database as ot_owner, as `ot migrate` does.
func migrateAll(ctx context.Context, t *testing.T, name string) {
	t.Helper()
	pgtest.RequireTimescale(t)
	admin := pgtest.ConnAs(t, name)
	for _, q := range []string{`CREATE EXTENSION IF NOT EXISTS timescaledb`, `GRANT CREATE ON DATABASE "` + name + `" TO ot_owner`} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	cfg, err := pgx.ParseConfig(pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, q := range []string{`SET ROLE ot_owner`, `CREATE SCHEMA IF NOT EXISTS meta`, `SET search_path TO meta`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	dir, err := pgtest.MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	p, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(dir), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
}

// migrationFiles are the names of the *.sql files of migrations/.
func migrationFiles(t *testing.T) []string {
	t.Helper()
	dir, err := pgtest.MigrationsDir()
	if err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(os.DirFS(dir), "*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations in %s: %v", filepath.Clean(dir), err)
	}
	return files
}

func isPermissionDenied(err error) bool {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "42501" {
		return true
	}
	return err != nil && strings.Contains(err.Error(), "permission denied")
}

// covers: A2
// TestWiredJobReadsAllowedPG runs, for the jobs wired in cmd/ot, the store reads each makes through the role its DSN
// line names, on the migrated empty schema. A permission error fails the test and names the job, the role and the
// error of the database, which names the table.
func TestWiredJobReadsAllowedPG(t *testing.T) {
	ctx := context.Background()
	files := migrationFiles(t)
	roles := pgtest.RolesForMigrations(t, files...)
	name := pgtest.NewDatabase(t, roles)
	migrateAll(ctx, t, name)
	d := newDeps()
	for _, w := range wiredReads() {
		t.Run(w.job+"/"+w.role, func(t *testing.T) {
			err := w.read(ctx, d, pgtest.ConnURL(t, name, w.role))
			switch {
			case err == nil:
			case isPermissionDenied(err):
				t.Errorf("job %s, role %s: %v", w.job, w.role, err)
			default:
				t.Logf("job %s, role %s: read failed, not a permission error: %v", w.job, w.role, err)
			}
		})
	}
}
