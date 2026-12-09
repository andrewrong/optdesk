package barpg

import (
	"context"
	"testing"
	"time"
)

func TestSpotPriceReadsTheCacheRow(t *testing.T) {
	t.Parallel()
	got := time.Date(2026, 12, 8, 15, 0, 5, 0, time.UTC)
	f := &fakeDB{rows: [][]any{{101.25, "USD", (*time.Time)(nil), got}}}
	s := &Store{db: f}
	r, ok, err := s.SpotPrice(context.Background(), 7)
	if err != nil || !ok {
		t.Fatalf("SpotPrice = %+v, %v, %v", r, ok, err)
	}
	if r.Price != 101.25 || r.Currency != "USD" || !r.ReceivedAt.Equal(got) || r.InstrumentID != 7 {
		t.Errorf("row = %+v", r)
	}
	if f.selArgs[0] != int64(7) {
		t.Errorf("args = %v, want the instrument id", f.selArgs)
	}
}

func TestSpotPriceNoRow(t *testing.T) {
	t.Parallel()
	_, ok, err := (&Store{db: &fakeDB{}}).SpotPrice(context.Background(), 7)
	if err != nil || ok {
		t.Errorf("SpotPrice = %v, %v; want no row and no error", ok, err)
	}
}
