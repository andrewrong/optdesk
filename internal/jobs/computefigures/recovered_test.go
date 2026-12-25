package computefigures

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

// endedMissing is the ledger of a key that ended retryable for a missing input and was closed as no_value, with the
// cursor past its day so the reconciler does not walk it again.
func endedMissing(t *testing.T, h *recHarness, k contracts.ExpectedKey, day contracts.Day) {
	t.Helper()
	ctx := context.Background()
	err := h.led.RecordRun(ctx, store.Run{ID: "old-" + k.SubjectKey, Day: day, Key: k, Status: store.RunDone,
		ErrorCode: string(contracts.Retryable), ReasonCode: "expired"})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.led.MarkPresent(ctx, day, k, store.StatusNoValue); err != nil {
		t.Fatal(err)
	}
	if err := h.led.SetCursor(ctx, store.Cursor{Day: shiftDay(todayDay, -1)}); err != nil {
		t.Fatal(err)
	}
}

func TestRecomputedReadingMarksPresent(t *testing.T) {
	t.Parallel()
	// covers: A1
	for _, tc := range []struct {
		name, figure, kind, subj string
		day                      contracts.Day
	}{
		{"legacy scan", ivName, kindUnderlying, "SPY", legacyDay},
		// before the first session the scan looks at, so only the run of today's key of the same subject reaches it
		{"recompute of an earlier day", "market.vix_term_ratio", kindMarket, "VIXCLS", "2026-11-26"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, h := legacyHarness(t, tc.day)
			// the series of the ratio arrived after the runs of the day had ended
			f.addPoint("VIXCLS", tc.day, 18)
			f.addPoint("VXVCLS", tc.day, 20)
			addLegacy(f, tc.figure, tc.kind, tc.subj, tc.day)
			k := keyOf(tc.figure, tc.kind, tc.subj)
			endedMissing(t, h, k, tc.day)
			h.reconcile(t, todayDay)
			if got := newestOf(t, f, tc.figure, tc.kind, tc.subj, tc.day); got.State != "ok" {
				t.Fatalf("reading: %+v, want it recomputed ok", got)
			}
			if got := h.led.markOf(tc.day, k); got != store.StatusPresent {
				t.Fatalf("mark of the recomputed key = %q, want present", got)
			}
		})
	}
}

func TestRecomputeStillMissingKeepsGap(t *testing.T) {
	t.Parallel()
	noInput := contracts.Day("2026-12-02") // the IBKR value of this day never arrived
	f, h := legacyHarness(t, noInput)
	addStillMissing(f, ivName, noInput)
	k := keyOf(ivName, kindUnderlying, "SPY")
	endedMissing(t, h, k, noInput)
	h.reconcile(t, todayDay)
	if got := h.led.markOf(noInput, k); got != store.StatusNoValue {
		t.Fatalf("mark of a key still missing = %q, want no_value", got)
	}
}

// cutReadings ends the context of the run at the first reading stored for cutDay, and fails reads under an ended
// context, as a database does.
type cutReadings struct {
	*fx
	cutDay contracts.Day
	cut    context.CancelFunc
}

func (c cutReadings) UpsertReadings(ctx context.Context, rows []contracts.ReadingRecord) (readingkey.WriteCount, error) {
	n, err := c.fx.UpsertReadings(ctx, rows)
	for _, r := range rows {
		if dayOf(r.Day) == c.cutDay {
			c.cut()
		}
	}
	return n, err
}

func (c cutReadings) LatestReadings(ctx context.Context, name, kind, subj string, from, to contracts.Day) ([]contracts.ReadingRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.fx.LatestReadings(ctx, name, kind, subj, from, to)
}

func TestCutRunStillHandsOutTheRecoveredKey(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, figure, kind, subj string
		day                      contracts.Day
	}{
		{"legacy scan", ivName, kindUnderlying, "SPY", legacyDay},
		{"recompute of an earlier day", "market.vix_term_ratio", kindMarket, "VIXCLS", "2026-11-26"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f, _ := legacyHarness(t, tc.day)
			f.addPoint("VIXCLS", tc.day, 18)
			f.addPoint("VXVCLS", tc.day, 20)
			addLegacy(f, tc.figure, tc.kind, tc.subj, tc.day)
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			stores := f.stores()
			stores.Readings = cutReadings{fx: f, cutDay: tc.day, cut: cancel}
			h := newRecHarnessAt(t, stores, sessionOf(todayDay).CloseAt.Add(30*time.Minute), todayDay)
			k := keyOf(tc.figure, tc.kind, tc.subj)
			h.job.Run(ctx, todayDay, []contracts.ExpectedKey{k})
			taker, ok := h.job.(interface {
				TakeRecovered() map[contracts.Day][]contracts.ExpectedKey
			})
			if !ok {
				t.Fatal("the job hands out no recovered keys")
			}
			if got := taker.TakeRecovered()[tc.day]; !slices.Contains(got, k) {
				t.Fatalf("recovered keys of %s = %v, want %v", tc.day, got, k)
			}
		})
	}
}
