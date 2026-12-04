//go:build pg

package ops

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// scanLedgerOf is the part of the scheduler ledger the weekly scan reads and writes.
type scanLedgerOf interface {
	LastScan(ctx context.Context) (time.Time, error)
	SetLastScan(ctx context.Context, at time.Time) error
}

func TestWeeklyScanStatePersistsInPostgres(t *testing.T) {
	t.Parallel()
	name := newSchedulerDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0080_scheduler_last_scan.sql")
	ctx := context.Background()
	open := func() scanLedgerOf {
		l, err := OpenSchedulerLedger(ctx, pgtest.ConnURL(t, name, "ot_runner"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = l.Close() })
		sl, ok := l.(scanLedgerOf)
		if !ok {
			t.Fatal("scheduler ledger keeps no last scan")
		}
		return sl
	}
	first := open()
	if at, err := first.LastScan(ctx); err != nil || !at.IsZero() {
		t.Fatalf("fresh database: last scan %s, err %v, want zero", at, err)
	}
	want := time.Date(2026, time.November, 8, 15, 4, 5, 0, time.UTC)
	if err := first.SetLastScan(ctx, want); err != nil {
		t.Fatal(err)
	}
	restarted := open() // a new connection pool over the same database: the process restarted
	if at, err := restarted.LastScan(ctx); err != nil || !at.Equal(want) {
		t.Fatalf("after restart: last scan %s, err %v, want %s", at, err, want)
	}
}
