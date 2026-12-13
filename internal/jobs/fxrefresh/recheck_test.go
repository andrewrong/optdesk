package fxrefresh

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/broker"
)

// covers: A4
func TestWeeklyConIDRecheckCoversStocksAndFX(t *testing.T) {
	t.Parallel()
	b := &fakeBroker{listed: true} // answers 9001
	h := &fakeHistory{bars: []broker.Bar{mkbar("2026-11-09", "153.2150")}}
	book := &pairBook{ids: map[string]int64{"fx:USD.JPY": 3001}}
	j, err := New(b, h, bookedMem{&memFx{}, book}, &memFx{}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), runDay, usdjpy); res.Err != nil {
		t.Fatal(res.Err)
	}
	if !slices.Contains(book.recorded, "fx:USD.JPY=9001") {
		t.Fatalf("an fx pair was not rechecked: recorded %v", book.recorded)
	}
}
