//go:build pg

package optionopenpg

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func TestVanishedClassRetirePG(t *testing.T) { // covers: A6
	ctx := context.Background()
	name := newDatabase(t)
	w, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_option_open"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	owner, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(ctx) })

	var refs []openquote.OptionRef
	for i, class := range []string{"COST1", "COST1", "COST"} {
		right := []string{"C", "P", "C"}[i]
		ref := openquote.OptionRef{UnderlyingID: 5, Currency: "USD", Exchange: "SMART", TradingClass: class, Multiplier: "100",
			Expiry: "2026-12-18", Strike: "720", Right: right, InstrumentID: int64(10 + i)}
		if err := w.PutOption(ctx, ref); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref)
	}
	if err := w.(openquote.OptionRetireStore).SetRetired(ctx, refs[:2], true); err != nil {
		t.Fatal(err)
	}
	var total, retired, stamped int
	err = owner.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE retired_at IS NOT NULL),
		count(*) FILTER (WHERE retired_at IS NOT NULL AND trading_class = 'COST1') FROM master.option_contract`).Scan(&total, &retired, &stamped)
	if err != nil || total != 3 || retired != 2 || stamped != 2 {
		t.Fatalf("total=%d retired=%d retired COST1=%d err=%v, want 3, 2, 2: the vanished class is stamped, nothing is deleted", total, retired, stamped, err)
	}
}
