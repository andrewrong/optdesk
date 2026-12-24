package reconcile

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/runner"
)

// repeatedKeyDueJob is a keyDueJob that the scheduler starts every ten minutes from 13:00 to 14:00.
type repeatedKeyDueJob struct{ keyDueJob }

func (repeatedKeyDueJob) Rules() runner.JobRules {
	return runner.JobRules{Scheduled: true, Calendar: "XNYS", Anchor: "time", Zone: "UTC", Offset: 13 * time.Hour,
		Every: 10 * time.Minute, Span: time.Hour}
}

// A key of a repeated job that falls due between two of its starts, or after the last, has no start to run it,
// so the check asks to be woken for it.
func TestReconcileNextWakeKeyBetweenSlots(t *testing.T) {
	t.Parallel()
	for name, due := range map[string]string{"between two starts": "2026-11-04T13:55:00Z", "after the last start": "2026-11-04T14:10:00Z"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			job := repeatedKeyDueJob{keyDueJob{scheduledJob: dueJob(keyA), due: map[string]time.Time{keyA.SubjectKey: utc(due)}}}
			_, clk, rec := wakeSetup(job)
			at, why := passAt(t, rec, clk, "2026-11-04T13:50:00Z")
			wantWake(t, at, why, due, "due")
		})
	}
}
