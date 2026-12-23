package main

import (
	"context"
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// recoveringJob plans one key and, after a run, hands out one recovered key.
type recoveringJob struct {
	key, recovered string
	ran            *bool
}

func (recoveringJob) ID() string { return "compute_figures" }

func (j recoveringJob) Plan(context.Context, contracts.Day) ([]contracts.ExpectedKey, string, error) {
	return []contracts.ExpectedKey{{DatasetID: "readings.reading", SubjectKey: j.key}}, j.key, nil
}

func (j recoveringJob) Run(context.Context, contracts.Day, []contracts.ExpectedKey) contracts.JobResult {
	*j.ran = true
	return contracts.JobResult{}
}

func (j recoveringJob) TakeRecovered() map[contracts.Day][]contracts.ExpectedKey {
	if !*j.ran {
		return nil
	}
	*j.ran = false
	return map[contracts.Day][]contracts.ExpectedKey{"2026-12-21": {{DatasetID: "readings.reading", SubjectKey: j.recovered}}}
}

func (recoveringJob) Rules() runner.JobRules { return runner.JobRules{} }

func (recoveringJob) Postcondition(context.Context, string, string, string) (bool, error) {
	return false, nil
}

// The runner sees the list-following decorator around the joined job, so the recovered keys must pass both.
func TestListedEaseJoinedHandsOutTheRecoveredKeys(t *testing.T) {
	t.Parallel()
	// covers: A1
	joined, err := withEase(
		recoveringJob{key: "v", recovered: "from valuation", ran: new(bool)},
		recoveringJob{key: "e", recovered: "from ease", ran: new(bool)})
	if err != nil {
		t.Fatal(err)
	}
	keys := []contracts.ExpectedKey{{DatasetID: "readings.reading", SubjectKey: "v"}, {DatasetID: "readings.reading", SubjectKey: "e"}}
	listed := &listedJob{newest: joined, snaps: map[contracts.Day][]planSnap{
		"2026-12-22": {{keys: map[contracts.ExpectedKey]bool{keys[0]: true, keys[1]: true}, inner: joined}},
	}}
	var job contracts.Job = listedPost{listedWin{listed}}
	job.Run(t.Context(), "2026-12-22", keys)

	taker, ok := job.(interface {
		TakeRecovered() map[contracts.Day][]contracts.ExpectedKey
	})
	if !ok {
		t.Fatal("the listed job hands out no recovered keys")
	}
	var got []string
	for _, k := range taker.TakeRecovered()["2026-12-21"] {
		got = append(got, k.SubjectKey)
	}
	if want := []string{"from valuation", "from ease"}; !slices.Equal(got, want) {
		t.Fatalf("recovered = %v, want %v", got, want)
	}
	if again := taker.TakeRecovered(); len(again) != 0 {
		t.Fatalf("taken twice: %v", again)
	}
}
