package main

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/computefigures"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
)

// declJob is a scheduled job that declares upstream jobs and inputs, as compute_figures does.
type declJob struct {
	*figJob
	after []string
	in    []contracts.ExpectedKey
}

func (j declJob) Rules() runner.JobRules {
	r := j.figJob.Rules()
	r.After = j.after
	return r
}
func (j declJob) Inputs(contracts.ExpectedKey) []contracts.ExpectedKey {
	return j.in
}

var declaredInput = []contracts.ExpectedKey{{DatasetID: "obs.price_bar", SubjectKey: "index:XSP"}}

// assembleDecl builds compute_figures of market m the way the wiring does, with and without the fundamentals store,
// over inner jobs that declare After (per market) and Inputs.
func assembleDecl(t *testing.T, withFundamentals bool, m shared.Market) contracts.Job {
	t.Helper()
	d := newDeps()
	mk := func() contracts.Job {
		return declJob{figJob: &figJob{keys: []string{"a"}}, after: []string{"up_" + m.ID}, in: declaredInput}
	}
	d.newComputeFigures = func(computefigures.ComputeStores, compute.Figures, compute.Rules, compute.Units, compute.SeriesOps,
		compute.Ease, clock.Clock) (contracts.Job, error) {
		return mk(), nil
	}
	d.withComputeMarket = func(j contracts.Job, _ shared.Market) (contracts.Job, error) { return j, nil }
	f := jobFactory{d: d}.withList(oneUSRow())
	f.market = m
	if withFundamentals {
		rec := withFundamentalsFakes(&d)
		fd := d.ext[extFundamentals].(fundamentalsDeps)
		fd.newFigures = func(computefigures.ComputeStores, compute.Figures, compute.Rules, compute.Units, compute.SeriesOps,
			computefigures.ValuationDeps, clock.Clock) (contracts.Job, error) {
			return mk(), nil
		}
		f.d.ext = map[string]any{extFundamentals: fd}
		f.fd = fd
		f.facts = fakeFactStore{rec}
	}
	j, err := f.computeFigures()
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func afterOf(j contracts.Job) []string {
	return runner.RulesOf(j).After
}

func TestAssembledJobsKeepSchedulingDeclarations(t *testing.T) {
	// covers: A1
	t.Parallel()
	for _, withFund := range []bool{false, true} {
		for _, m := range marketsOf("compute_figures") {
			j := assembleDecl(t, withFund, m)
			if got, want := afterOf(j), []string{"up_" + m.ID}; !slices.Equal(got, want) {
				t.Errorf("%s fundamentals=%v (%T): After = %v, want %v", m.ID, withFund, j, got, want)
			}
			in, ok := j.(inputsOf)
			if !ok {
				t.Errorf("%s fundamentals=%v (%T): Inputs is lost", m.ID, withFund, j)
				continue
			}
			if got := in.Inputs(contracts.ExpectedKey{}); !slices.Equal(got, declaredInput) {
				t.Errorf("%s fundamentals=%v: Inputs = %v, want %v", m.ID, withFund, got, declaredInput)
			}
		}
	}
}

func TestAssembledComputeFiguresKeepsAfterWithFundamentals(t *testing.T) {
	// covers: A2
	t.Parallel()
	for _, m := range marketsOf("compute_figures") {
		j := assembleDecl(t, true, m)
		if got, want := afterOf(j), []string{"up_" + m.ID}; !slices.Equal(got, want) {
			t.Errorf("%s (%T): After = %v, want %v", m.ID, j, got, want)
		}
	}
}
