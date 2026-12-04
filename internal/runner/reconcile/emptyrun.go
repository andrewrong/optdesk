package reconcile

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// reasonEmptyRun is the reason of a run that ended without error and left no usable row: the key stays
// unmarked and the next round asks again.
const reasonEmptyRun = "empty_run"

// reasonEmpty is the reason of the run that reached the cap: the source is empty for the day.
const reasonEmpty = "empty"

// reasonEarly is the reason of a run that began before the key was due: it marks nothing, whatever it returned.
const reasonEarly = "early"

// emptyRetrier is the optional method of a job that must not be marked done by a run without usable rows. The
// cap is the number of empty runs after which the key is recorded as empty (the job's config states it).
type emptyRetrier interface {
	EmptyRetryCap() int
}

// emptyVerdict decides the mark of a run of a job that opted in with EmptyRetryCap. handled is false when the
// run has usable rows and the ordinary verdict goes on.
func (k *keyRunner) emptyVerdict(
	ctx context.Context, job contracts.Job, day contracts.Day, key contracts.ExpectedKey, res contracts.JobResult, rec *store.Run,
) (status store.PresentStatus, handled bool) {
	er, ok := job.(emptyRetrier)
	if !ok {
		return "", false
	}
	if kd, ok := job.(runner.KeyDue); ok {
		if at, known := kd.KeyDueAt(string(day), key.SubjectKey); known && k.clk.Now().Before(at) {
			rec.ReasonCode = reasonEarly
			k.logKept(ctx, job, key, day, reasonEarly)
			return "", true
		}
	}
	if rc, ok := job.(rowCounter); ok {
		// The real table decides: rows there make the day done, none leaves it retryable.
		if n, err := rc.UsableRows(ctx, string(day), key.SubjectKey); err == nil && n > 0 {
			return store.StatusPresent, true
		}
	} else if res.Usable+res.Returned > 0 {
		return "", false
	}
	if k.countEmptyRuns(ctx, day, key)+1 >= er.EmptyRetryCap() {
		rec.ReasonCode = reasonEmpty
		return store.StatusNoValue, true
	}
	rec.ReasonCode = reasonEmptyRun
	k.logKept(ctx, job, key, day, reasonEmptyRun)
	return "", true
}

// logKept writes the one INFO line of a key kept retryable or of a mark taken back: job, key, day and reason.
func (k *keyRunner) logKept(ctx context.Context, job contracts.Job, key contracts.ExpectedKey, day contracts.Day, reason string) {
	k.log.InfoContext(ctx, "key kept retryable", "job", job.ID(), "dataset", key.DatasetID, "key", key.SubjectKey, "day", string(day), "reason", reason)
}

// countEmptyRuns is the number of runs of key on day kept retryable for being empty.
func (k *keyRunner) countEmptyRuns(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) int {
	runs, err := k.ops.Runs(ctx, day)
	if err != nil {
		return 0
	}
	n := 0
	for _, r := range runs {
		if r.Key == key && r.ReasonCode == reasonEmptyRun {
			n++
		}
	}
	return n
}

// lastFinishOf is the newest FinishedAt of a run with the given reason, zero when there is none.
func lastFinishOf(runs []store.Run, reason string) time.Time {
	var last time.Time
	for _, run := range runs {
		if run.ReasonCode == reason && run.FinishedAt.After(last) {
			last = run.FinishedAt
		}
	}
	return last
}

// keptRetryable reports whether run is a run that leaves its key retryable and counts as no attempt.
func keptRetryable(run store.Run) bool {
	return run.ReasonCode == reasonEmptyRun || run.ReasonCode == reasonEarly
}

// heldBack reports whether the runs of a key hold its next run back: before the close, an empty_before_close run
// holds it for emptyRetryGap and retryBeforeCloseCap retryable runs end it; at any time an empty_run holds it for
// emptyRetryGap, so a source that has nothing yet is not asked on every turn.
func heldBack(runs []store.Run, closeAt, now time.Time, beforeClose bool) bool {
	if beforeClose && (now.Sub(lastEmptyFinish(runs)) < emptyRetryGap || retriesBeforeClose(runs, closeAt) >= retryBeforeCloseCap) {
		return true
	}
	return now.Sub(lastFinishOf(runs, reasonEmptyRun)) < emptyRetryGap
}
