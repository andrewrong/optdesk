package instrument

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

func jpySpec(typ, name string) store.InstrumentSpec {
	return store.InstrumentSpec{Type: typ, Name: name, Currency: "JPY", MIC: "XTKS",
		CalendarID: "XTKS", PriceIncrement: "0.01", LotSize: "1"}
}

// covers: A1
func TestResolveAcceptsFXPairWithDot(t *testing.T) {
	t.Parallel()
	f := newFake()
	key := store.Identifier{Scheme: "ibkr_conid", Value: "113342317"}
	id, err := (&instrumentStore{db: f}).ResolveInstrument(context.Background(), key, jpySpec("fx", "USD.JPY"), nil)
	if err != nil {
		t.Fatalf("fx USD.JPY rejected: %v", err)
	}
	if id == 0 || f.ids[key] != id {
		t.Fatalf("conid not recorded: id %d ids %v", id, f.ids)
	}
}

// covers: A2
func TestResolveRejectsTokyoStockWithDot(t *testing.T) {
	t.Parallel()
	f := newFake()
	key := store.Identifier{Scheme: "ibkr_conid", Value: "777"}
	_, err := (&instrumentStore{db: f}).ResolveInstrument(context.Background(), key, jpySpec("stock", "7203.T"), nil)
	assertPermanent(t, err)
	if !strings.Contains(err.Error(), "of a JPY instrument has a dot") {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(f.stmts) != 0 {
		t.Fatalf("statements ran: %v", f.stmts)
	}
}
