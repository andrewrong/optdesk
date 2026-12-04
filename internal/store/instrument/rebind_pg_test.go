//go:build pg

package instrument

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// covers: A5
func TestResolveRebindPg(t *testing.T) {
	name := newDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0082_identifier_conid_recheck.sql")
	ctx := context.Background()
	s := openMaster(t, name)
	osi := []store.Identifier{{Scheme: "osi", Value: "COST  261218C01000000"}}
	conid := func(v string) store.Identifier { return store.Identifier{Scheme: "ibkr_conid", Value: v} }
	first, err := s.ResolveInstrument(ctx, conid("555"), goodSpec(), osi)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // the second call rebinds to the same conid again
		id, err := s.ResolveInstrument(ctx, conid("999"), goodSpec(), osi)
		if err != nil || id != first {
			t.Fatalf("rebind %d: id %d (want %d), err %v", i, id, first, err)
		}
	}
	c := connectAs(t, name, "")
	var oldClosed, newOpen, oldRows, newRows, osiOpen int
	err = c.QueryRow(ctx, `SELECT
 count(*) FILTER (WHERE value = '555' AND valid_to IS NOT NULL),
 count(*) FILTER (WHERE value = '999' AND valid_to IS NULL),
 count(*) FILTER (WHERE value = '555'),
 count(*) FILTER (WHERE value = '999'),
 count(*) FILTER (WHERE scheme = 'osi' AND valid_to IS NULL)
FROM master.instrument_identifier WHERE instrument_id = $1`, first).Scan(&oldClosed, &newOpen, &oldRows, &newRows, &osiOpen)
	if err != nil {
		t.Fatal(err)
	}
	if oldClosed != 1 || newOpen != 1 || oldRows != 1 || newRows != 1 || osiOpen != 1 {
		t.Fatalf("closed old %d, open new %d, old rows %d, new rows %d, open osi %d: want 1 each", oldClosed, newOpen, oldRows, newRows, osiOpen)
	}
}
