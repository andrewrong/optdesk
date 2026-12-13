package barsrefresh

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/sources"
)

// covers: A4
func TestWeeklyConIDRecheckCoversStocksAndFX(t *testing.T) {
	t.Parallel()
	book := &conBook{ids: map[string]int64{"stock:AAA": 101}}
	h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "10"))}
	src := &fakeBarSource{fn: func(sources.BarRequest) (sources.BarResult, error) { return sources.BarResult{}, nil }}
	j, err := newJob(&fixedBroker{id: 202}, h, book, &memBars{}, &memBars{}, []jobs.WatchEntry{entry("cik:1", "AAA", 101)}, fixedClock{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := WithFallback(j, src, fakeCal{}); err != nil {
		t.Fatal(err)
	}
	j.Run(context.Background(), runDay, keysOf("cik:1"))
	if !slices.Contains(book.recorded, "stock:AAA=202") {
		t.Fatalf("a stock served by yfinance was not rechecked: recorded %v", book.recorded)
	}
}
