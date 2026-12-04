package main

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store"
)

type homeFakeIndexIDs []store.InstrumentName

func (f homeFakeIndexIDs) IndexIDs(context.Context, []string) ([]store.InstrumentName, error) {
	return f, nil
}

func TestHomeIndexIDs(t *testing.T) {
	t.Parallel()
	rd := siteReaders{ext: map[string]any{siteMarketStateIndexIDsKey: market_state_page.IndexIDReader(homeFakeIndexIDs{
		{InstrumentID: 1, Type: "index", Name: "SPX"}, {InstrumentID: 2, Type: "index", Name: "NDX"},
		{InstrumentID: 3, Type: "index", Name: "RUT"}, {InstrumentID: 4, Type: "index", Name: "RUT"},
	})}}
	got, err := homeIndexIDs(context.Background(), rd)
	if err != nil {
		t.Fatal(err)
	}
	if got["SPX"] != 1 || got["NDX"] != 2 || got["RUT"] != 0 {
		t.Errorf("ids = %v, want SPX 1, NDX 2, RUT 0 (ambiguous)", got)
	}
	none, err := homeIndexIDs(context.Background(), siteReaders{})
	if err != nil || none != nil {
		t.Errorf("no reader: %v, %v", none, err)
	}
}
