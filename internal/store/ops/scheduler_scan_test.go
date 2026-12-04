package ops

import (
	"context"
	"testing"
	"time"
)

// scanStateDB keeps what SetLastScan wrote, the way the table does across a restart.
type scanStateDB struct {
	fakeDB
	stored *time.Time
}

func (d *scanStateDB) Exec(ctx context.Context, sql string, args ...any) error {
	if sql == setLastScanSQL {
		at := args[0].(time.Time)
		d.stored = &at
	}
	return d.fakeDB.Exec(ctx, sql, args...)
}

func (d *scanStateDB) Select(_ context.Context, sql string, _ []any, scan func(scanner) error) error {
	if sql != selectLastScanSQL || d.stored == nil {
		return nil
	}
	return scan(rowScanner{[]any{d.stored}})
}

func TestWeeklyScanStatePersists(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := &scanStateDB{}
	first := &schedLedger{db: db}
	if at, err := first.LastScan(ctx); err != nil || !at.IsZero() {
		t.Fatalf("fresh store: last scan %s, err %v, want zero", at, err)
	}
	want := time.Date(2026, time.November, 8, 15, 4, 5, 0, time.UTC)
	if err := first.SetLastScan(ctx, want); err != nil {
		t.Fatal(err)
	}
	restarted := &schedLedger{db: db}
	if at, err := restarted.LastScan(ctx); err != nil || !at.Equal(want) {
		t.Fatalf("after restart: last scan %s, err %v, want %s", at, err, want)
	}
}
