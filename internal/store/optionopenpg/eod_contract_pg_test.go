//go:build pg

package optionopenpg

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/andrewrong/optdesk/internal/store/openquote"
	"github.com/andrewrong/optdesk/internal/store/pgtest"
)

// TestEodWritesOptionContractPg: the option_eod writer role can insert and update master.option_contract after
// migration 0085, and could not before it.
func TestEodWritesOptionContractPg(t *testing.T) {
	t.Parallel()
	// covers: A7
	ctx := context.Background()
	name := newDatabase(t)
	admin, err := pgx.Connect(ctx, pgtest.ConnURL(t, name, ""))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, `GRANT CONNECT ON DATABASE "`+name+`" TO ot_w_option_eod`); err != nil {
		t.Fatal(err)
	}
	w, err := Open(ctx, pgtest.ConnURL(t, name, "ot_w_option_eod"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	ref := openquote.OptionRef{UnderlyingID: 5, Currency: "USD", Exchange: "SMART", TradingClass: "COST", Multiplier: "100",
		Expiry: "2026-12-18", Strike: "690", Right: "C", InstrumentID: 6}
	if err := w.PutOption(ctx, ref); err == nil {
		t.Fatal("option_eod wrote option_contract before migration 0085")
	}
	raw, err := os.ReadFile("../../../migrations/0085_missing_contract_reason.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	_, grants, ok := strings.Cut(up, "GRANT USAGE ON SCHEMA master")
	if !ok {
		t.Fatal("0085 has no grants")
	}
	if _, err := admin.Exec(ctx, "GRANT USAGE ON SCHEMA master"+grants); err != nil {
		t.Fatalf("apply the grants of 0085: %v", err)
	}
	if err := w.PutOption(ctx, ref); err != nil {
		t.Fatal(err)
	}
	ref.InstrumentID = 7 // a rebound contract is an update of the same identity
	if err := w.PutOption(ctx, ref); err != nil {
		t.Fatal(err)
	}
	refs, err := w.ListOptions(ctx, 5)
	if err != nil || len(refs) != 1 || refs[0].InstrumentID != 7 {
		t.Fatalf("stored %+v, %v", refs, err)
	}
}
