package main

import (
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
