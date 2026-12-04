package instrument

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// conBook is what the jobs use to keep the ibkr_conid of a named instrument; the store is asked for it at run time.
type conBook interface {
	ConID(ctx context.Context, instrumentType, name string) (int64, bool, error)
	RecordConID(ctx context.Context, spec store.InstrumentSpec, conID int64) (int64, error)
}

func bookOf(t *testing.T, f *fakeDB) conBook {
	t.Helper()
	b, ok := any(&instrumentStore{db: f}).(conBook)
	if !ok {
		t.Fatal("the instrument store does not keep the ibkr_conid of a named instrument")
	}
	return b
}

func indexSpec() store.InstrumentSpec {
	return store.InstrumentSpec{Type: "index", Name: "SPX", Currency: "USD", PriceIncrement: "0.01", LotSize: "1"}
}

// covers: A3
func TestConIDReadsTheIdentifierTable(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.rows = [][]any{{"4001"}}
	id, ok, err := bookOf(t, f).ConID(context.Background(), "index", "SPX")
	if err != nil || !ok || id != 4001 {
		t.Fatalf("ConID = %d, %v, %v", id, ok, err)
	}
	f.rows = nil
	if id, ok, err := bookOf(t, f).ConID(context.Background(), "index", "NDX"); err != nil || ok || id != 0 {
		t.Fatalf("absent name = %d, %v, %v", id, ok, err)
	}
}

// covers: A3
func TestRecordConIDCreatesTheInstrumentWithItsConID(t *testing.T) {
	t.Parallel()
	f := newFake()
	prev, err := bookOf(t, f).RecordConID(context.Background(), indexSpec(), 5005)
	if err != nil || prev != 0 {
		t.Fatalf("prev %d, err %v", prev, err)
	}
	if _, ok := f.ids[store.Identifier{Scheme: "ibkr_conid", Value: "5005"}]; !ok {
		t.Fatalf("no ibkr_conid 5005 written: %v", f.ids)
	}
}

// covers: A4
func TestRecordConIDReplacesADifferentOne(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.answer = func(_ string, args []any, scan func(scanner) error) (bool, error) {
		if len(args) == 2 && args[0] == "index" && args[1] == "SPX" {
			return true, scan(valsScanner{int64(100), "4001"})
		}
		return false, nil
	}
	prev, err := bookOf(t, f).RecordConID(context.Background(), indexSpec(), 4002)
	if err != nil || prev != 4001 {
		t.Fatalf("prev %d, err %v", prev, err)
	}
	if got := f.ids[store.Identifier{Scheme: "ibkr_conid", Value: "4002"}]; got != 100 {
		t.Fatalf("ibkr_conid 4002 belongs to %d, want instrument 100", got)
	}
	if f.events[len(f.events)-1] != "commit" {
		t.Fatalf("events %v", f.events)
	}
}

func TestRecordConIDSameWritesNothing(t *testing.T) {
	t.Parallel()
	f := newFake()
	f.answer = func(_ string, args []any, scan func(scanner) error) (bool, error) {
		if len(args) == 2 && args[0] == "index" && args[1] == "SPX" {
			return true, scan(valsScanner{int64(100), "4001"})
		}
		return false, nil
	}
	if prev, err := bookOf(t, f).RecordConID(context.Background(), indexSpec(), 4001); err != nil || prev != 4001 {
		t.Fatalf("prev %d, err %v", prev, err)
	}
	if len(f.ids) != 0 {
		t.Fatalf("wrote %v", f.ids)
	}
}
