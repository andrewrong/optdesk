package spotrefresh

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

// covers: A2
// TestSpotRefreshClosedMarketNoCall: outside the session (before the open, after the close round, a holiday, the JP
// lunch break) a run asks the broker nothing and writes nothing, and the plan holds no key for the slot.
func TestSpotRefreshClosedMarketNoCall(t *testing.T) {
	t.Parallel()
	entries := []jobs.WatchEntry{entry("US", "STK", "AAA", "USD", 101), entry("JP", "STK", "7203", "JPY", 201)}
	last := map[string]float64{"AAA": 10, "7203": 3000}
	for _, c := range []struct {
		name, market, now, day, slot string
		inPlan                       bool // whether the plan of testDay holds the slot; a holiday is another day
	}{
		{"before the open", "us", "2026-12-09T14:00:20Z", testDay, "0900", false},
		{"after the close round", "us", "2026-12-09T22:00:20Z", testDay, "1700", false},
		{"holiday", "us", "2026-12-10T15:00:20Z", "2026-12-10", "1000", false},
		{"lunch break", "jp", "2026-12-09T03:00:20Z", testDay, "1200", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, c.now, entries, last)
			if c.day == testDay && r.hasKey(t, c.market, c.slot) {
				t.Errorf("the plan holds a key for %s", c.slot)
			}
			r.jobs[c.market].Run(context.Background(), contracts.Day(c.day), []contracts.ExpectedKey{{DatasetID: DatasetID, SubjectKey: c.slot}})
			if n := r.b.callCount(); n != 0 {
				t.Errorf("%d broker calls, want none", n)
			}
			if r.w.calls != 0 || r.w.count() != 0 {
				t.Errorf("%d writes and %d rows, want none", r.w.calls, r.w.count())
			}
		})
	}
}
