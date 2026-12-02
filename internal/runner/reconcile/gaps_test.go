package reconcile

import (
	"context"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observationmem"
)

type fixedGaps map[contracts.ExpectedKey]KeyState

func (f fixedGaps) KeyStates(context.Context, contracts.Day) (map[contracts.ExpectedKey]KeyState, error) {
	return f, nil
}

func TestGapDrivenBackfill(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		ledger  store.PresentStatus
		state   KeyState
		wantRun bool
	}{
		{"ledger present, store has no value", store.StatusPresent, KeyOpen, true},
		{"ledger no_value, store has no value", store.StatusNoValue, KeyOpen, true},
		{"ledger empty, store has the value", "", KeyFilled, false},
		{"ledger empty, gap abandoned", "", KeyAbandoned, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			l := bfSetup(bfDay, keyA)
			if tc.ledger != "" {
				l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{keyA: tc.ledger}
			}
			job := &fakeJob{keys: []contracts.ExpectedKey{keyA}, results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Returned: 1, Usable: 1}}}
			rec := forceRec(l, afterClose(), job)
			WithGapReader(rec, fixedGaps{keyA: tc.state})

			if _, err := rec.BackfillWith(context.Background(), bfDay, nil, runner.BackfillOptions{}); err != nil {
				t.Fatal(err)
			}
			if got := len(job.calls) > 0; got != tc.wantRun {
				t.Fatalf("job ran = %v, want %v", got, tc.wantRun)
			}
		})
	}
}

func TestLedgerPresentIgnored(t *testing.T) {
	t.Parallel()
	l := bfSetup("2026-11-03", keyA)
	l.present[bfDay] = map[contracts.ExpectedKey]store.PresentStatus{keyA: store.StatusPresent}
	job := &fakeJob{keys: []contracts.ExpectedKey{keyA}, results: map[contracts.ExpectedKey]contracts.JobResult{keyA: {Returned: 1, Usable: 1}}}
	led := observationmem.NewMemory(nil)
	kr := NewKeyRunner(l, nil, afterClose()).(*keyRunner)
	WithAttemptLedger(kr, led)
	rec := newReconciler(l, nil, oneDay(), afterClose(), []contracts.Job{job}, runner.WindowRule{CalendarID: "XNYS"}, kr)
	WithGapReader(rec, fixedGaps{keyA: KeyOpen})

	if err := rec.Reconcile(context.Background(), bfDay); err != nil {
		t.Fatal(err)
	}
	if len(job.calls) == 0 {
		t.Fatal("catch-up did not request a key the store lacks")
	}
	at, err := led.Attempts(context.Background(), keyA.DatasetID)
	if err != nil || len(at) != 1 || at[0].Key != (completeness.Key{Dataset: keyA.DatasetID, Subject: keyA.SubjectKey, Day: completeness.ObservationDay(bfDay)}) {
		t.Fatalf("attempts %+v, err %v", at, err)
	}
}
