package computefigures

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// windowSessions are six sessions before todayDay (2026-12-07): the 5th counting back is 2026-11-30.
var windowSessions = []contracts.Day{"2026-11-27", "2026-11-30", "2026-12-01", "2026-12-02", "2026-12-03", "2026-12-04"}

func TestLegacyScanOnlyRecentSessions(t *testing.T) {
	t.Parallel()
	// covers: A1
	f, h := legacyHarness(t, windowSessions...)
	sixth, fifth := windowSessions[0], windowSessions[1]
	addLegacy(f, ivName, kindUnderlying, "SPY", sixth)
	addLegacy(f, ivName, kindUnderlying, "SPY", fifth)
	h.job.Run(context.Background(), todayDay, nil)
	if got := newestOf(t, f, ivName, kindUnderlying, "SPY", sixth); got.Rev != 1 || got.State != "missing_input" {
		t.Fatalf("reading of the 6th session back: %+v, want it untouched at rev 1", got)
	}
	if got := newestOf(t, f, ivName, kindUnderlying, "SPY", fifth); got.Rev != 2 || got.State != "ok" {
		t.Fatalf("reading of the 5th session back: %+v, want ok at rev 2", got)
	}
}

func TestLegacyScanStillRecoversRecentDay(t *testing.T) {
	t.Parallel()
	f, h := legacyHarness(t, windowSessions...)
	day := windowSessions[len(windowSessions)-1]
	addLegacy(f, ivName, kindUnderlying, "SPY", day)
	k := keyOf(ivName, kindUnderlying, "SPY")
	endedMissing(t, h, k, day)
	h.reconcile(t, todayDay)
	if got := newestOf(t, f, ivName, kindUnderlying, "SPY", day); got.Rev != 2 || got.State != "ok" {
		t.Fatalf("recent reading after the scan: %+v, want ok at rev 2", got)
	}
	if got := h.led.markOf(day, k); got != store.StatusPresent {
		t.Fatalf("mark of the recovered key = %q, want present", got)
	}
}

func TestOlderDayRecomputedByItsOwnRun(t *testing.T) {
	t.Parallel()
	f, h := legacyHarness(t, windowSessions...)
	older := windowSessions[0]
	addLegacy(f, ivName, kindUnderlying, "SPY", older)
	h.job.Run(context.Background(), todayDay, nil) // the scan after the start
	res := h.job.Run(context.Background(), older, []contracts.ExpectedKey{keyOf(ivName, kindUnderlying, "SPY")})
	if res.Err != nil {
		t.Fatalf("run of the older day: %v", res.Err)
	}
	if got := newestOf(t, f, ivName, kindUnderlying, "SPY", older); got.Rev != 2 || got.State != "ok" || got.Value == nil {
		t.Fatalf("older reading after its own run: %+v, want a value, ok at rev 2", got)
	}
}
