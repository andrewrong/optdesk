package spotrefresh

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/jobs"
)

// covers: A5
// TestSpotRefreshLineCap: a round of more symbols than the line cap asks them all, and never holds more lines than
// the cap at once (the test manifest allows 4 lines).
func TestSpotRefreshLineCap(t *testing.T) {
	t.Parallel()
	var entries []jobs.WatchEntry
	last := map[string]float64{}
	for i, s := range []string{"A1", "A2", "A3", "A4", "A5", "A6", "A7"} {
		entries = append(entries, entry("US", "STK", s, "USD", int64(100+i)))
		last[s] = float64(10 + i)
	}
	r := newRig(t, "2026-12-09T15:00:20Z", entries, last)
	res := r.run(t, "us", "1000")
	if res.Err != nil {
		t.Fatalf("run: %v", res.Err)
	}
	if got := len(r.b.asked()); got != 7 {
		t.Fatalf("broker asked %d symbols, want 7", got)
	}
	if r.b.maxLines > 4 {
		t.Fatalf("%d lines held at once, cap is 4", r.b.maxLines)
	}
	if r.w.count() != 7 {
		t.Fatalf("%d rows stored, want 7", r.w.count())
	}
}
