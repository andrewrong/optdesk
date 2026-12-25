//go:build pg

package snapshot

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// A write to the chain of one underlying changes its mark and no other one.
func TestChainMarksFollowWrites(t *testing.T) {
	// covers: A2
	t.Parallel()
	name := newDatabase(t)
	a, other := sessionRow(t, capA, 0, fp(1.25)), sessionRow(t, capA, 0, fp(4))
	other.InstrumentID, other.UnderlyingID = 11, 7
	insertEod(t, name, a, other)
	r, err := OpenConidDayReader(context.Background(), pgtest.ConnURL(t, name, "ot_ro_pages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	marker, ok := r.(interface {
		ChainMarks(context.Context) (map[int64]map[contracts.Day]string, error)
	})
	if !ok {
		t.Fatal("the reader gives no chain marks")
	}
	read := func() map[int64]map[contracts.Day]string {
		m, err := marker.ChainMarks(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	before := read()
	insertEod(t, name, sessionRow(t, capB, 10, fp(1.5)))
	after := read()
	const day = contracts.Day("2026-11-06")
	if before[8][day] == "" || after[8][day] == before[8][day] || after[7][day] != before[7][day] {
		t.Fatalf("before %v after %v", before, after)
	}
}
