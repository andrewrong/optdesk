package sched

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// A key the runner ended unfillable is listed in the gap list with its reason (window_passed or outage).
func TestGapsListUnfillableKey(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{"window_passed", "outage"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			r := newGapRig(tickerStart)
			r.addRun(withReason(store.Run{Status: store.RunDone}, reason))
			r.ops.mark(gapKey, store.StatusNoValue)
			r.sync(t, nil)
			r.wantGap(t, reason)
		})
	}
}
