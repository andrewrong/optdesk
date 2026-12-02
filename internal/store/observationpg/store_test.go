package observationpg

import (
	"context"
	"strings"
	"testing"
	"time"

	c "github.com/andrewrong/optdesk/internal/store/completeness"
)

type fakeDB struct {
	execs []string
	inTx  int
}

func (f *fakeDB) InTx(_ context.Context, fn func(execer) error) error { f.inTx++; return fn(f) }
func (f *fakeDB) Exec(_ context.Context, sql string, _ ...any) (int64, error) {
	f.execs = append(f.execs, sql)
	return 1, nil
}
func (f *fakeDB) Select(context.Context, string, []any, func(scanner) error) error { return nil }
func (f *fakeDB) Close() error                                                     { return nil }

func TestBackfillIdempotentSQL(t *testing.T) {
	t.Parallel()
	db := &fakeDB{}
	s := &Store{db: db}
	fetched := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	row := c.Stored{Key: c.Key{Dataset: "d", Subject: "s", Day: "2026-11-27"}, Source: "fred", FetchedAt: fetched, Status: c.StatusOK, Value: "1"}
	if err := s.WriteRaw(context.Background(), []c.Stored{row, row}); err != nil {
		t.Fatal(err)
	}
	if db.inTx != 1 || len(db.execs) != 2 {
		t.Fatalf("one transaction, one upsert per row: %d tx, %d execs", db.inTx, len(db.execs))
	}
	if !strings.Contains(db.execs[0], "ON CONFLICT (dataset, subject, obs_day, source) DO UPDATE") {
		t.Fatal("write must be an upsert by (key, source)")
	}
}

func TestWriteRawRefusesBadRow(t *testing.T) {
	t.Parallel()
	db := &fakeDB{}
	fetched := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	bad := c.Stored{Key: c.Key{Dataset: "d", Day: "2026-11-27"}, Source: "fred", FetchedAt: fetched, Status: c.StatusSourceAbsent}
	if err := (&Store{db: db}).WriteRaw(context.Background(), []c.Stored{bad}); err == nil || len(db.execs) != 0 {
		t.Fatalf("source_absent without evidence must be refused before any write: %v", err)
	}
}

func TestLedgerNoCompletionColumns(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"present", "done", "complete", " ok "} {
		if strings.Contains(attemptSQL, bad) || strings.Contains(attemptsSQL, bad) {
			t.Errorf("ledger SQL mentions %q", bad)
		}
	}
}
