package reconcile

import (
	"context"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// recoveringJob is a fakeJob whose run fills the key fills of the day it runs.
type recoveringJob struct {
	*fakeJob
	fills contracts.ExpectedKey
	day   contracts.Day
}

func (j *recoveringJob) TakeRecovered() map[contracts.Day][]contracts.ExpectedKey {
	return map[contracts.Day][]contracts.ExpectedKey{j.day: {j.fills}}
}

// The run of the first key of a turn fills the second one, which ended retryable after the close: the turn must not
// then close the second one as no_value.
func TestRecoveredKeyOfSameTurnStaysPresent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	led := newLedger()
	led.cursor = store.Cursor{Day: "2026-11-03"}
	closeAt := utc("2026-11-04T21:00:00Z")
	if err := led.PutWindow(ctx, store.Window{DatasetID: keyA.DatasetID, Day: rkDay, CloseAt: closeAt}); err != nil {
		t.Fatal(err)
	}
	err := led.RecordRun(ctx, store.Run{ID: "old-b", Day: rkDay, Key: keyB, Status: store.RunDone,
		FinishedAt: utc("2026-11-04T22:00:00Z"), ErrorCode: string(contracts.Retryable)})
	if err != nil {
		t.Fatal(err)
	}
	job := &recoveringJob{fakeJob: &fakeJob{keys: []contracts.ExpectedKey{keyA, keyB}}, fills: keyB, day: rkDay}
	rec := NewWithRule(led, oneDay(), clockwork.NewFakeClockAt(utc("2026-11-04T23:00:00Z")), []contracts.Job{job},
		runner.WindowRule{CalendarID: "XNYS"})
	if err := rec.Reconcile(ctx, rkDay); err != nil {
		t.Fatal(err)
	}
	present, _ := led.Present(ctx, rkDay)
	if present[keyB] != store.StatusPresent {
		t.Fatalf("mark of the key filled by the run of the other = %q, want present", present[keyB])
	}
}
