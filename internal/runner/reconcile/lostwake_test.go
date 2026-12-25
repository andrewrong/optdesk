package reconcile

import (
	"context"
	"errors"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

// cursorFails is a ledger whose Cursor read fails once, after ok more reads; a negative ok never fails.
type cursorFails struct {
	*spyLedger
	ok *int
}

func (l cursorFails) Cursor(ctx context.Context) (store.Cursor, error) {
	if *l.ok == 0 {
		*l.ok = -1
		return store.Cursor{}, errors.New("database timeout")
	}
	if *l.ok > 0 {
		*l.ok--
	}
	return l.spyLedger.Cursor(ctx)
}

func TestInputArrivalWakesOnlyDependentsAfterAFailedCheck(t *testing.T) {
	t.Parallel()
	const day = 24 * 3600e9
	for _, tc := range []struct {
		name string
		// outside is set when the input is marked between two checks, else a run of the failing check marks it.
		outside bool
		// reads is how many reads of the cursor succeed in the failing check before the one that fails.
		reads int
		// quiet is set when the failed check leaves nothing that is to be checked at once.
		quiet bool
	}{
		{"the check that takes the arrival fails", true, 1, true},
		{"the round that follows an arrival of the same check fails", false, 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// covers: A2
			bars := orderedJob{fakeJob: &fakeJob{id: "bars", keys: []contracts.ExpectedKey{keyA},
				results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Retryable}}}},
				closeAfter: day}
			figures, _ := reader("figures", keyC, keyA)
			led := cursorFails{spyLedger: bfSetup("2026-11-03"), ok: new(int)}
			*led.ok = -1
			clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
			rec := forceRec(led, clk, bars, figures)
			passAt(t, rec, clk, "2026-11-04T18:00:00Z")
			bars.results[keyA] = contracts.JobResult{Returned: 1, Usable: 1}
			at := "2026-11-04T18:15:00Z"
			if tc.outside {
				at = "2026-11-04T18:05:00Z" // bars is not due yet
				if err := led.MarkPresent(context.Background(), bfDay, keyA, store.StatusPresent); err != nil {
					t.Fatal(err)
				}
				rec.board.mark(bfDay, keyA)
			}
			*led.ok = tc.reads
			clk.Advance(utc(at).Sub(clk.Now()))
			ctx, _ := shared.WithRequest(context.Background(), shared.Request{Targeted: true, Woken: tc.outside})
			if err := rec.Reconcile(ctx, bfDay); err == nil {
				t.Fatal("the check did not fail")
			}
			if tc.quiet && rec.Woken() {
				t.Fatal("a failed check asks to be run again at once")
			}
			targetedAt(t, rec, clk, bfDay, "2026-11-04T18:30:00Z")
			if got := led.present[bfDay][keyC]; got != store.StatusPresent {
				t.Fatalf("the reader's key = %q after the retry of the failed check, want present", got)
			}
		})
	}
}
