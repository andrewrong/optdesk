//go:build pg

package instrument

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// covers: A3
func TestConIDFromIdentifierTable(t *testing.T) {
	name := newDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0082_identifier_conid_recheck.sql")
	ctx := context.Background()
	s := openMaster(t, name).(conBook)
	if _, ok, err := s.ConID(ctx, "index", "SPX"); err != nil || ok {
		t.Fatalf("before: ok %v, err %v", ok, err)
	}
	if _, err := s.RecordConID(ctx, indexSpec(), 4001); err != nil {
		t.Fatal(err)
	}
	if id, ok, err := s.ConID(ctx, "index", "SPX"); err != nil || !ok || id != 4001 {
		t.Fatalf("after: %d %v %v", id, ok, err)
	}
}

// covers: A4
func TestWeeklyConIDRecheck(t *testing.T) {
	name := newDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0082_identifier_conid_recheck.sql")
	ctx := context.Background()
	s := openMaster(t, name).(conBook)
	if _, err := s.RecordConID(ctx, indexSpec(), 4001); err != nil {
		t.Fatal(err)
	}
	prev, err := s.RecordConID(ctx, indexSpec(), 4002)
	if err != nil || prev != 4001 {
		t.Fatalf("replace: prev %d, err %v", prev, err)
	}
	if id, ok, err := s.ConID(ctx, "index", "SPX"); err != nil || !ok || id != 4002 {
		t.Fatalf("after replace: %d %v %v", id, ok, err)
	}
	var open, closed int
	err = connectAs(t, name, "").QueryRow(ctx, `SELECT count(*) FILTER (WHERE valid_to IS NULL), count(*) FILTER (WHERE valid_to IS NOT NULL)
FROM master.instrument_identifier WHERE scheme = 'ibkr_conid'`).Scan(&open, &closed)
	if err != nil || open != 1 || closed != 1 {
		t.Fatalf("open %d closed %d, %v", open, closed, err)
	}
}
