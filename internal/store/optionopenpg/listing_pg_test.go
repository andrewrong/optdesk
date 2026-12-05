//go:build pg

package optionopenpg

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

func TestListingAndRetirePg(t *testing.T) {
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

	rows := []openquote.ListingRecord{
		{SessionDay: "2026-12-04", UnderlyingID: 5, Expiry: "2026-12-18", Class: "COST", Right: "C", ConID: 728859448, Strike: "690", Multiplier: "100", ListedAt: listAt},
		{SessionDay: "2026-12-04", UnderlyingID: 5, Expiry: "2026-12-18", Class: "COST", Right: "P", ConID: 728859449, Strike: "690", Multiplier: "100", ListedAt: listAt},
	}
	lw := w.(openquote.OptionListingStore)
	for range 2 { // the same day's reconcile twice
		if err := lw.PutListing(ctx, rows); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM master.option_listing`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("listing rows = %d (%v), want 2 after writing the same answer twice", n, err)
	}
	bad := rows[0]
	bad.Right = "X"
	if err := lw.PutListing(ctx, []openquote.ListingRecord{rows[0], bad}); err == nil {
		t.Fatal("a row with a bad right was accepted")
	}

	ref := openquote.OptionRef{UnderlyingID: 5, Currency: "USD", Exchange: "SMART", TradingClass: "COST", Multiplier: "100",
		Expiry: "2026-12-18", Strike: "720", Right: "C", InstrumentID: 6}
	if err := w.PutOption(ctx, ref); err != nil {
		t.Fatal(err)
	}
	retired := func() bool {
		refs, err := w.ListOptions(ctx, 5)
		if err != nil || len(refs) != 1 {
			t.Fatalf("refs %v, err %v", refs, err)
		}
		return refs[0].Retired
	}
	rw := w.(openquote.OptionRetireStore)
	if retired() {
		t.Fatal("a new contract is retired")
	}
	if err := rw.SetRetired(ctx, []openquote.OptionRef{ref}, true); err != nil || !retired() {
		t.Fatalf("retire: %v, retired=%v", err, retired())
	}
	if err := rw.SetRetired(ctx, []openquote.OptionRef{ref}, false); err != nil || retired() {
		t.Fatalf("clear: %v, retired=%v", err, retired())
	}
	if err := rw.SetRetired(ctx, []openquote.OptionRef{ref}, true); err != nil {
		t.Fatal(err)
	}
	if err := w.PutOption(ctx, ref); err != nil || retired() {
		t.Fatalf("a contract stored again stays retired: %v", err)
	}
}

func TestLastListedDayPg(t *testing.T) {
	ctx := context.Background()
	name := newDatabase(t)
	w, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_option_open"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	lw := w.(openquote.OptionListingStore)
	row := func(day, strike string) openquote.ListingRecord {
		return openquote.ListingRecord{SessionDay: contracts.Day(day), UnderlyingID: 5, Expiry: "2026-12-18", Class: "COST", Right: "C",
			ConID: 728859448, Strike: strike, Multiplier: "100", ListedAt: listAt}
	}
	if err := lw.PutListing(ctx, []openquote.ListingRecord{row("2026-11-20", "720"), row("2026-11-21", "720.00"), row("2026-11-24", "690")}); err != nil {
		t.Fatal(err)
	}
	day, ok, err := lw.LastListedDay(ctx, 728859448, "720")
	if err != nil || !ok || day != "2026-11-21" {
		t.Fatalf("last day of 720 = %q ok=%v err=%v, want 2026-11-21", day, ok, err)
	}
	if _, ok, err := lw.LastListedDay(ctx, 728859448, "700"); err != nil || ok {
		t.Fatalf("a strike never listed: ok=%v err=%v", ok, err)
	}
}
