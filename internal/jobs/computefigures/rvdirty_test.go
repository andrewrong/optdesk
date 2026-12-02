package computefigures

import (
	"context"
	"testing"
)

// revsOf is the newest rev of the SPX rv20 reading of each stored day.
func revsOf(t *testing.T, f *fx, from, to int) map[string]int {
	t.Helper()
	out := map[string]int{}
	for i := from; i <= to; i++ {
		d := shiftDay(dayD, -i)
		rows, err := f.LatestReadings(context.Background(), rvName, "underlying", "SPX", d, d)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			out[string(d)] = r.Rev
			if r.State != "ok" {
				t.Fatalf("%s stored %s: no missing row may be written for an earlier day", d, r.State)
			}
		}
	}
	return out
}

func TestJobFingerprintInvalidateRecomputesAffectedRangeOnly(t *testing.T) {
	t.Parallel()
	f := world()
	b := &fakeBars{}
	closes := alternating(60)
	b.addFor(11, "trades", dayD, closes)
	st := f.rvStores()
	st.PriceBars = b
	j := rvJobOn(t, st, realFigs())
	runAll(t, j)
	before := revsOf(t, f, 1, 30)
	if len(before) == 0 {
		t.Fatal("the first run stored no earlier day")
	}
	runAll(t, j)
	if after := revsOf(t, f, 1, 30); len(after) != len(before) {
		t.Fatalf("an unchanged input stored rows: %v -> %v", before, after)
	}
	// the bar 30 sessions before the as-of day changes: it reaches that day and the 19 after it, no others.
	rows := b.rows["11|trades"]
	idx := len(rows) - 1 - 30
	rows[idx].Close = "250"
	runAll(t, j)
	after := revsOf(t, f, 1, 30)
	for i := 1; i <= 30; i++ {
		d := string(shiftDay(dayD, -i))
		bumped := after[d] > before[d]
		want := 30-i >= 0 && 30-i < rv20Window
		if bumped != want {
			t.Fatalf("%s bumped=%v want %v", d, bumped, want)
		}
	}
}
