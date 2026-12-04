package reconcile

import (
	"context"
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// A KeyDue key of 2026-11-04 falls due at 11-05 11:00Z, after the window close (11-04 21:00Z).
const (
	cdDay = contracts.Day("2026-11-04")
	cdDue = "2026-11-05T11:00:00Z"
)

func cdSetup(now string) (*fakeLedger, *emptyJob, *reconciler) {
	led := newLedger()
	led.cursor = store.Cursor{Day: "2026-11-03"}
	job := newEmptyJob(6)
	job.due = utc(cdDue)
	job.set(contracts.JobResult{Returned: 2, Usable: 2})
	return led, job, emptyRec(led, clockwork.NewFakeClockAt(utc(now)), job)
}

func cdEarlyRun(led *fakeLedger) {
	_ = led.RecordRun(context.Background(), store.Run{
		ID: "2026-11-04|ds|a|1", Day: cdDay, Key: keyA, Status: store.RunDone,
		FinishedAt: utc("2026-11-04T22:00:00Z"), ReturnedN: 2, UsableN: 2,
	})
}

func TestEarlyRunWithEarlyCloseStartsRunAfterDue(t *testing.T) {
	t.Parallel()
	// covers: A1
	ctx := context.Background()
	led, job, rec := cdSetup("2026-11-05T11:00:01Z")
	cdEarlyRun(led)
	if err := rec.Reconcile(ctx, cdDay); err != nil {
		t.Fatal(err)
	}
	present, _ := led.Present(ctx, cdDay)
	if job.runs() != 1 || present[keyA] != store.StatusPresent {
		t.Fatalf("runs %d present %v, want one run after the due time and the key present", job.runs(), present)
	}
}

func TestKeyDueCloseDeferredInRunkeyAndUpended(t *testing.T) {
	t.Parallel()
	// covers: A2
	ctx := context.Background()
	// runkey: past the stored close but before due+24h the run is not late
	led, job, rec := cdSetup(cdDue)
	if err := rec.Reconcile(ctx, cdDay); err != nil {
		t.Fatal(err)
	}
	runs, _ := led.Runs(ctx, cdDay)
	if job.runs() != 1 || len(runs) != 1 || runs[0].ReasonCode == reasonLate {
		t.Fatalf("runs %+v: the close before the due time is not deferred in runkey", runs)
	}

	// upended: an empty run one hour ago holds the key while the deferred close has not come
	led, job, rec = cdSetup("2026-11-04T22:00:00Z")
	runs = []store.Run{{
		ID: "2026-11-04|ds|a|1", Day: cdDay, Key: keyA, Status: store.RunDone, ErrorCode: string(contracts.Retryable),
		ReasonCode: reasonEmptyBeforeClose, FinishedAt: utc("2026-11-04T21:00:00Z"),
	}}
	dc := newDayCtx(cdDay, plan{}, nil, false)
	if err := led.PutWindow(ctx, store.Window{DatasetID: keyA.DatasetID, Day: cdDay, CloseAt: utc("2026-11-04T21:00:00Z")}); err != nil {
		t.Fatal(err)
	}
	got, err := rec.upstreamEnded(ctx, dc, job, cdDay, []contracts.ExpectedKey{keyA},
		map[contracts.ExpectedKey]store.PresentStatus{}, map[contracts.ExpectedKey][]store.Run{keyA: runs})
	if err != nil {
		t.Fatal(err)
	}
	if got != upRunning {
		t.Fatalf("upstream state %v, want upRunning: the close is not deferred in upended", got)
	}
}
