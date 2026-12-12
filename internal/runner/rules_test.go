package runner_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

type bareJob struct{}

func (bareJob) ID() string { return "bare" }
func (bareJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return nil, "", nil
}
func (bareJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	return contracts.JobResult{}
}

// legacyJob answers every optional method one by one, as the jobs do today.
type legacyJob struct{ bareJob }

func (legacyJob) Schedule() (string, string, string, time.Duration) {
	return "XTKS", "session_close", "Asia/Tokyo", 40 * time.Minute
}
func (legacyJob) Repeat() (time.Duration, time.Duration) { return 5 * time.Minute, time.Hour }
func (legacyJob) Window() (string, time.Duration, time.Duration) {
	return "XTKS", time.Minute, 2 * time.Hour
}
func (legacyJob) After() []string         { return []string{"a", "b"} }
func (legacyJob) RunBound() time.Duration { return 3 * time.Minute }
func (legacyJob) RestartSensitive() bool  { return true }

// ruledJob answers Rules() only.
type ruledJob struct {
	bareJob
	rules runner.JobRules
}

func (j ruledJob) Rules() runner.JobRules { return j.rules }

// covers: A1
func TestRulesOfFromLegacyMethods(t *testing.T) {
	t.Parallel()
	win := runner.WindowRule{CalendarID: "XTKS", OpenOffset: time.Minute, CloseOffset: 2 * time.Hour}
	want := runner.JobRules{
		Scheduled: true, Calendar: "XTKS", Anchor: "session_close", Zone: "Asia/Tokyo", Offset: 40 * time.Minute,
		Window: &win, After: []string{"a", "b"}, Every: 5 * time.Minute, Span: time.Hour,
		RunBound: 3 * time.Minute, RestartSensitive: true,
	}
	if got := runner.RulesOf(legacyJob{}); !reflect.DeepEqual(got, want) {
		t.Errorf("RulesOf(legacy) = %+v, want %+v", got, want)
	}
	if got := runner.RulesOf(bareJob{}); !reflect.DeepEqual(got, runner.JobRules{}) {
		t.Errorf("RulesOf(bare) = %+v, want the zero value", got)
	}
	own := runner.JobRules{Scheduled: true, Calendar: "XNYS", Anchor: "time", Offset: time.Hour}
	if got := runner.RulesOf(ruledJob{rules: own}); !reflect.DeepEqual(got, own) {
		t.Errorf("RulesOf(ruled) = %+v, want %+v", got, own)
	}
}
