package instrument

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/stockreg"
)

// covers: A4
func TestInstrumentResolveUsesClass(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	key := store.Identifier{Scheme: "ibkr_conid", Value: "113342317"}

	// fx with a dotted code is accepted, a JPY stock with one is refused.
	if _, err := (&instrumentStore{db: newFake()}).ResolveInstrument(ctx, key, jpySpec("fx", "USD.JPY"), nil); err != nil {
		t.Fatalf("fx USD.JPY rejected: %v", err)
	}
	if _, err := (&instrumentStore{db: newFake()}).ResolveInstrument(ctx, key, jpySpec("stock", "7203.T"), nil); err == nil {
		t.Fatal("JPY stock 7203.T accepted")
	}

	// A registered Tokyo stock without a calendar takes the calendar of its class, not the US one.
	spec, err := registrationSpec(stockreg.Registration{ConID: 7, Kind: "stock", Symbol: "7203", Market: "JP", Currency: "JPY"})
	if err != nil {
		t.Fatal(err)
	}
	if spec.CalendarID != "XTKS" {
		t.Fatalf("calendar = %q, want XTKS", spec.CalendarID)
	}
	spec, err = registrationSpec(stockreg.Registration{ConID: 8, Kind: "stock", Symbol: "AAPL", Market: "US", Currency: "USD"})
	if err != nil || spec.CalendarID != "XNYS" {
		t.Fatalf("US calendar = %q, %v", spec.CalendarID, err)
	}

	// An unknown instrument type is refused by the class, not guessed from the currency.
	if _, err := (&instrumentStore{db: newFake()}).ResolveInstrument(ctx, key, jpySpec("bond", "X"), nil); err == nil {
		t.Fatal("unknown type accepted")
	}
}
