package reconcile

import (
	"context"
	"slices"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// ungated is an inputReader whose inputs only wake it: its runs do not wait for them.
type ungated struct{ inputReader }

func (ungated) Gates(contracts.ExpectedKey) []contracts.ExpectedKey { return nil }

func TestInputArrivalWakesOnlyDependentsThatRanWithoutIt(t *testing.T) {
	t.Parallel()
	// covers: A2
	const day = 24 * 3600e9
	bars := orderedJob{fakeJob: &fakeJob{id: "bars", keys: []contracts.ExpectedKey{keyA},
		results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Err: kindErr{kind: contracts.Retryable}}}},
		closeAfter: day}
	inner, _ := reader("figures", keyC, keyA)
	inner.results = map[contracts.ExpectedKey]contracts.JobResult{keyC: {Err: missingInput{}}}
	led := bfSetup("2026-11-03")
	clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
	rec := forceRec(led, clk, bars, ungated{inner})
	passAt(t, rec, clk, "2026-11-04T18:00:00Z")
	if !slices.Equal(inner.calls, []contracts.ExpectedKey{keyC}) {
		t.Fatalf("the figure ran %v, want once without its input", inner.calls)
	}
	bars.results[keyA], inner.results = contracts.JobResult{Returned: 1, Usable: 1}, nil
	targetedAt(t, rec, clk, bfDay, "2026-11-04T18:15:00Z")
	if got := led.present[bfDay][keyC]; got != store.StatusPresent {
		t.Fatalf("the figure's key = %q in the round its input arrived, want present", got)
	}
}

// A missing key for which no input can arrive any more is retried by time.
func TestInputArrivalWakesOnlyDependentsThatCanBeWoken(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		// marked is set when the input is in the plan and marked, else no job plans it.
		marked bool
	}{
		{"the input is marked already", true},
		{"no job plans the input", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// covers: A2
			figures, _ := reader("figures", keyC, keyA)
			figures.results = map[contracts.ExpectedKey]contracts.JobResult{keyC: {Err: missingInput{}}}
			jobs := []contracts.Job{figures}
			led := bfSetup("2026-11-03")
			if tc.marked {
				jobs = append(jobs, orderedJob{fakeJob: &fakeJob{id: "bars", keys: []contracts.ExpectedKey{keyA}},
					closeAfter: figures.closeAfter})
				if err := led.MarkPresent(context.Background(), bfDay, keyA, store.StatusPresent); err != nil {
					t.Fatal(err)
				}
			}
			clk := clockwork.NewFakeClockAt(utc("2026-11-04T12:00:00Z"))
			rec := forceRec(led, clk, jobs...)
			at, why := passAt(t, rec, clk, "2026-11-04T18:00:00Z")
			wantWake(t, at, why, "2026-11-04T18:15:00Z", "retry")
			figures.results[keyC] = contracts.JobResult{Returned: 1, Usable: 1}
			targetedAt(t, rec, clk, bfDay, "2026-11-04T18:15:00Z")
			if got := led.present[bfDay][keyC]; got != store.StatusPresent {
				t.Fatalf("the figure's key = %q after its retry, want present", got)
			}
		})
	}
}
