package reconcile

import (
	"testing"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

func attemptRec(now string) *reconciler {
	job := &scriptJob{keys: []contracts.ExpectedKey{keyA}}
	return newReconciler(newLedger(), nil, oneDay(), clockwork.NewFakeClockAt(utc(now)), []contracts.Job{job}, runner.WindowRule{CalendarID: "XNYS"}, nil)
}

func attemptRun(finished string, usable int) store.Run {
	return store.Run{
		ID: "2026-11-04|ds|a|1", Day: lateDay, Key: keyA, Status: store.RunDone,
		FinishedAt: utc(finished), ReturnedN: usable, UsableN: usable,
	}
}

func TestEarlyRunDoesNotBlockScheduledRun(t *testing.T) {
	t.Parallel()
	// covers: A4
	due := utc("2026-11-04T14:00:00Z")
	rec := attemptRec("2026-11-04T14:00:01Z")
	runs := []store.Run{attemptRun("2026-11-04T09:00:00Z", 2)}
	if _, start, _ := rec.nextAttemptDue(runs, utc("2026-11-04T21:00:00Z"), due); !start {
		t.Fatal("an ok run before the due time blocks the scheduled run")
	}
}

func TestEmptyRunDoesNotBlockScheduledRun(t *testing.T) {
	t.Parallel()
	// covers: A5
	due := utc("2026-11-04T14:00:00Z")
	rec := attemptRec("2026-11-04T16:00:00Z")
	runs := []store.Run{attemptRun("2026-11-04T15:00:00Z", 0)}
	if _, start, _ := rec.nextAttemptDue(runs, utc("2026-11-04T21:00:00Z"), due); !start {
		t.Fatal("a run with no usable rows blocks the next run")
	}
}

func TestRunAfterDueTimeStillCounts(t *testing.T) {
	t.Parallel()
	due := utc("2026-11-04T14:00:00Z")
	rec := attemptRec("2026-11-04T16:00:00Z")
	runs := []store.Run{attemptRun("2026-11-04T15:00:00Z", 2)}
	if _, start, _ := rec.nextAttemptDue(runs, utc("2026-11-04T21:00:00Z"), due); start {
		t.Fatal("a run with rows after the due time is re-run")
	}
}
