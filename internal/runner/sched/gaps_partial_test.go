package sched

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/store"
)

// A key the runner closed as partial (usable rows, not complete) is not complete: catch-up keeps its gap open.
func TestGapsPartialClosedKeyStaysOpen(t *testing.T) {
	t.Parallel()
	for name, run := range map[string]store.Run{
		"retryable": withReason(retryRun, "partial"),
		"done":      withReason(store.Run{Status: store.RunDone, ReturnedN: 5, UsableN: 2}, "partial"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newGapRig(tickerStart)
			r.addRun(run)
			r.ops.mark(gapKey, store.StatusNoValue)
			r.sync(t, nil)
			r.wantGap(t, "expired")
		})
	}
}
