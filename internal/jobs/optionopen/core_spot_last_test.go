package optionopen

import (
	"context"
	"testing"
)

func TestOpenSpotUsesLastWithoutRetry(t *testing.T) { // covers: A4
	t.Parallel()
	b := newFake(100)
	r := newCore(b).Pull(context.Background(), []Target{target(1, 11, ClassAroundSpot, 95, Put)})
	if p := rowOf(t, r, 11).UnderlyingPrice; p == nil || *p != 100 {
		t.Errorf("underlying price %v, want 100", p)
	}
	if b.underCalls != 3 {
		t.Errorf("underlying snapshots %d, want 3 (open, refresh and group end, no extra retry)", b.underCalls)
	}
}
