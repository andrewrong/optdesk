package optionopenpg

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/openquote"
)

func TestPutListingWritesOneRowPerContractInOneTransaction(t *testing.T) {
	t.Parallel()
	s, f := newStore()
	rows := []openquote.ListingRecord{
		{SessionDay: "2026-12-04", UnderlyingID: 5, Expiry: "2026-12-18", Class: "COST", Right: "C", ConID: 728859448, Strike: "690",
			Multiplier: "100", ListedAt: listAt},
		{SessionDay: "2026-12-04", UnderlyingID: 5, Expiry: "2026-12-18", Class: "COST", Right: "P", ConID: 728859449, Strike: "690",
			Multiplier: "100", ListedAt: listAt},
	}
	if err := s.PutListing(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	if f.inTx != 1 || len(f.sqls) != 2 {
		t.Fatalf("transactions %d, statements %d: want 1 and 2", f.inTx, len(f.sqls))
	}
	for _, want := range []string{"master.option_listing", `ON CONFLICT (session_day, underlying_id, expiry, class, "right", conid)`} {
		if !strings.Contains(f.sqls[0], want) {
			t.Errorf("statement lacks %q: %s", want, f.sqls[0])
		}
	}
}

func TestPutListingWithNoRowsMakesNoCall(t *testing.T) {
	t.Parallel()
	s, f := newStore()
	if err := s.PutListing(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if f.inTx != 0 || len(f.sqls) != 0 {
		t.Fatalf("a database call was made: %d tx, %v", f.inTx, f.sqls)
	}
}

func TestSetRetiredSetsAndClearsTheMark(t *testing.T) {
	t.Parallel()
	ref := openquote.OptionRef{UnderlyingID: 5, Currency: "USD", Exchange: "SMART", TradingClass: "COST", Multiplier: "100",
		Expiry: "2026-12-18", Strike: "720", Right: "C"}
	for _, c := range []struct {
		retired bool
		want    string
	}{{true, "retired_at = now()"}, {false, "retired_at = NULL"}} {
		s, f := newStore()
		if err := s.SetRetired(context.Background(), []openquote.OptionRef{ref}, c.retired); err != nil {
			t.Fatal(err)
		}
		if len(f.sqls) != 1 || !strings.Contains(f.sqls[0], c.want) || !strings.Contains(f.sqls[0], "master.option_contract") {
			t.Fatalf("retired=%v: %v", c.retired, f.sqls)
		}
	}
	s, f := newStore()
	if err := s.SetRetired(context.Background(), nil, true); err != nil || len(f.sqls) != 0 || f.inTx != 0 {
		t.Fatalf("no contracts must make no call: %v %v", err, f.sqls)
	}
}

func TestPutOptionClearsTheRetiredMark(t *testing.T) {
	t.Parallel()
	s, f := newStore()
	ref := openquote.OptionRef{UnderlyingID: 5, Currency: "USD", Exchange: "SMART", TradingClass: "COST", Multiplier: "100",
		Expiry: "2026-12-18", Strike: "690", Right: "C", InstrumentID: 9}
	if err := s.PutOption(context.Background(), ref); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.sqls[0], "retired_at = NULL") {
		t.Fatalf("a contract stored again must not stay retired: %s", f.sqls[0])
	}
}
