package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// bareJob is a job that declares no Rules().
type bareJob struct{ contracts.Job }

func (bareJob) ID() string { return "bare_job" }

// partialJob is scheduled but names no zone for its time anchor.
type partialJob struct{ contracts.Job }

func (partialJob) ID() string { return "partial_job" }
func (partialJob) Rules() runner.JobRules {
	return runner.JobRules{Scheduled: true, Calendar: "XNYS", Anchor: "time"}
}

func TestAssemblyRejectsJobWithoutRules(t *testing.T) {
	t.Parallel()
	// covers: A1
	for _, j := range []contracts.Job{bareJob{}, partialJob{}} {
		err := checkJobRules([]contracts.Job{j})
		if err == nil || !strings.Contains(err.Error(), j.ID()) {
			t.Errorf("%s: err = %v, want an error naming the job", j.ID(), err)
		}
	}
}

func TestAssemblyAcceptsProductionJobRules(t *testing.T) {
	t.Parallel()
	var js []contracts.Job
	for _, j := range productionRuleJobs(t) {
		js = append(js, j)
	}
	if err := checkJobRules(js); err != nil {
		t.Fatal(err)
	}
}

// quietJob is a job whose rules declare no slot.
type quietJob struct{ contracts.Job }

func (quietJob) ID() string             { return "quiet_job" }
func (quietJob) Rules() runner.JobRules { return runner.JobRules{} }

func TestAssemblyRejectsUnlistedUnscheduledJob(t *testing.T) {
	t.Parallel()
	// covers: A3
	err := checkJobRulesAllowing([]contracts.Job{quietJob{}}, nil)
	if err == nil || !strings.Contains(err.Error(), "quiet_job") {
		t.Fatalf("err = %v, want an error naming quiet_job", err)
	}
	if err := checkJobRulesAllowing([]contracts.Job{quietJob{}}, []string{"quiet_job"}); err != nil {
		t.Fatalf("a listed job is refused: %v", err)
	}
	if err := checkJobRules([]contracts.Job{quietJob{}}); err == nil {
		t.Fatal("checkJobRules lets an unlisted unscheduled job through")
	}
}

func TestUnscheduledJobsMatchList(t *testing.T) {
	t.Parallel()
	// covers: A4
	var got []string
	for id, j := range productionRuleJobs(t) {
		if !runner.RulesOf(j).Scheduled {
			got = append(got, id)
		}
	}
	slices.Sort(got)
	want := slices.Sorted(slices.Values(requestOnlyJobs))
	if !slices.Equal(got, want) {
		t.Errorf("unscheduled production jobs %v, the list has %v", got, want)
	}
}
