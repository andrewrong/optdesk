package barsrefresh

import (
	"context"
	"testing"
)

// covers: A1
func TestBarsRefreshIncludesXsp(t *testing.T) {
	t.Parallel()
	m, err := DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, ix := range m.Indexes {
		if ix.Symbol != "XSP" {
			continue
		}
		n++
		if ix.SecType != "IND" || ix.Exchange != "CBOE" || ix.Currency != "USD" {
			t.Errorf("XSP entry %+v, want IND CBOE USD", ix)
		}
	}
	if n != 1 {
		t.Fatalf("XSP listed %d times, want once", n)
	}
}

// covers: A3
func TestXspBackfillDepthMatchesSpx(t *testing.T) {
	t.Parallel()
	h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "10"))}
	j, _ := build(t, h, &memBars{})
	if res := j.Run(context.Background(), runDay, keysOf("index:SPX", "index:XSP")); res.Err != nil {
		t.Fatal(res.Err)
	}
	depth := map[string]int{}
	for _, q := range h.queries {
		depth[q.Contract.Symbol] = q.DurationDays
	}
	if depth["SPX"] == 0 || depth["XSP"] != depth["SPX"] {
		t.Fatalf("backfill days %v, want XSP equal to SPX", depth)
	}
}
