//go:build pg

package instrument

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

type usdJPYResolver struct{ calls int }

func (r *usdJPYResolver) ResolveContract(_ context.Context, _ broker.Contract) (broker.Resolved, error) {
	r.calls++
	return broker.Resolved{Listed: true, Contract: broker.Contract{ConID: 113342317}}, nil
}

// covers: A3
// TestFXRefreshRecordsUSDJPYConID runs the con_id step of fx_refresh (shared.ConIDFor with the fx_refresh spec of
// USD.JPY) against the real instrument store on an empty book: the con_id is recorded and returned for fetching.
func TestFXRefreshRecordsUSDJPYConID(t *testing.T) {
	name := newDatabase(t)
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0082_identifier_conid_recheck.sql")
	applyMigration(t, pgtest.ConnURL(t, name, ""), "0089_instrument_symbol_jpy_fx.sql")
	ctx := context.Background()
	book := openMaster(t, name).(shared.ConIDBook)
	spec := store.InstrumentSpec{Type: "fx", Name: "USD.JPY", Currency: "JPY", Status: "active", PriceIncrement: "0.001", LotSize: "1"}
	res := &usdJPYResolver{}
	id, err := shared.ConIDFor(ctx, book, res, spec, broker.Contract{SecType: "CASH", Symbol: "USD", Exchange: "IDEALPRO", Currency: "JPY"})
	if err != nil || id != 113342317 {
		t.Fatalf("ConIDFor: %d, %v", id, err)
	}
	if got, ok, err := book.ConID(ctx, "fx", "USD.JPY"); err != nil || !ok || got != 113342317 {
		t.Fatalf("recorded: %d %v %v", got, ok, err)
	}
	if _, err := shared.ConIDFor(ctx, book, res, spec, broker.Contract{}); err != nil || res.calls != 1 {
		t.Fatalf("second call: calls %d, err %v", res.calls, err)
	}
}
