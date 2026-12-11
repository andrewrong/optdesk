package main

import (
	"slices"
	"testing"
)

// covers: A1
func TestIvHistoryJpCollectsAfterTokyoClose(t *testing.T) {
	t.Parallel()
	ms := marketsOf(jobIvHistory)
	if len(ms) != 2 || ms[0].ID != "iv_history" || ms[0].Calendar != "XNYS" || ms[1].ID != "iv_history_jp" ||
		ms[1].Calendar != "XTKS" || ms[1].Zone != "Asia/Tokyo" || ms[1].Offset <= 0 {
		t.Fatalf("iv_history instances %+v, want iv_history on XNYS and iv_history_jp on XTKS after the Tokyo close", ms)
	}
	if !ms[0].Rest || ms[1].Rest {
		t.Fatalf("the US instance must take the rest and the Tokyo one must not: %+v", ms)
	}
	if !slices.Contains(familyIDs(), "iv_history_jp") {
		t.Error("iv_history_jp is no registered family")
	}
}

// covers: A3
func TestComputeFiguresJpAfterIvHistoryJp(t *testing.T) {
	t.Parallel()
	m, ok := marketOfInstance("compute_figures", "compute_figures_jp")
	if !ok || !slices.Contains(m.After, "iv_history_jp") {
		t.Fatalf("compute_figures_jp after %v, want it to include iv_history_jp", m.After)
	}
}
