package barsrefresh

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Design: R-optdesk-238. Package presence knows a stored bar by the name of its instrument; the job's key of a watch
// entry is its issuer (cik:..., edinet:...).

func TestBackfillStoredBarIsPresent(t *testing.T) {
	t.Parallel()
	// covers: A2
	h := &fakeHistory{answer: fixed(mkbar("2026-11-09", "11.0"))}
	st := &memBars{rows: []contracts.PriceBar{stored(101, "2026-11-08", "11.0", 1)}}
	j, _ := build(t, h, st, entry("cik:0000000001", "AAA", 101))
	// the bar of the run day is stored under the instrument name AAA, as obs.price_bar presence names it
	if _, err := WithPresence(j, fakePresence{"AAA": true}); err != nil {
		t.Fatal(err)
	}
	if res := j.Run(context.Background(), runDay, keysOf("cik:0000000001")); res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(h.queries) != 0 {
		t.Fatalf("a key whose bar is stored was asked again: %+v", h.queries)
	}
}
