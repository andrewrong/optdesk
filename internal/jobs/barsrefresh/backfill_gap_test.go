package barsrefresh

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// A gap key of a past day (index: or stock:) is asked again by the repair run of that day.
func TestBackfillRerunsGapKeys(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"index:SPX", "stock:" + "SMH"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			h := &fakeHistory{answer: fixed(mkbar("2026-11-05", "11.0"))}
			st := &memBars{rows: []contracts.PriceBar{stored(7001, "2026-11-02", "10.0", 1)}}
			j, _ := build(t, h, st)
			if _, err := WithPresence(j, fakePresence{}); err != nil { // the contract has no bar of the day: a gap
				t.Fatal(err)
			}
			if res := j.Run(context.Background(), pastDay, keysOf(key)); res.Err != nil {
				t.Fatal(res.Err)
			}
			if len(h.queries) == 0 || h.queries[0].End != string(pastDay) {
				t.Fatalf("gap key %s was not re-asked for %s: %+v", key, pastDay, h.queries)
			}
		})
	}
}
