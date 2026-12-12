package reconcile

import (
	"context"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// rulesOnlyJob answers Rules() and none of the single-purpose methods.
type rulesOnlyJob struct{ rules runner.JobRules }

func (rulesOnlyJob) ID() string { return "ruled" }
func (rulesOnlyJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return nil, "", nil
}
func (rulesOnlyJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	return contracts.JobResult{}
}
func (j rulesOnlyJob) Rules() runner.JobRules { return j.rules }

// covers: A4
func TestReconcileRulesFromJobRules(t *testing.T) {
	t.Parallel()
	def := runner.WindowRule{CalendarID: "XNYS", CloseOffset: time.Hour}
	job := rulesOnlyJob{runner.JobRules{
		Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Zone: "Asia/Tokyo", Offset: 30 * time.Minute,
		Window:   &runner.WindowRule{CalendarID: "XTKS", OpenOffset: time.Minute, CloseOffset: 5 * time.Hour},
		RunBound: 7 * time.Minute,
	}}

	if got, want := ruleOf(job, def), job.rules.Window; got != *want {
		t.Errorf("ruleOf = %+v, want %+v", got, *want)
	}
	if got := runBound(job); got != 7*time.Minute {
		t.Errorf("runBound = %v, want 7m", got)
	}
	sess := daySessions{"XTKS": {CalendarID: "XTKS", IsSession: true,
		OpenAt: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), CloseAt: time.Date(2026, 11, 6, 6, 30, 0, 0, time.UTC)}}
	at, ok, err := slotAt(job, sess, def)
	if err != nil || !ok {
		t.Fatalf("slotAt = %v, %v, %v", at, ok, err)
	}
	if want := time.Date(2026, 11, 6, 7, 0, 0, 0, time.UTC); !at.Equal(want) {
		t.Errorf("slotAt = %v, want %v", at, want)
	}
}
