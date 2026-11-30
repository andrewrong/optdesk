package datacheck

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/finding"
)

// TestEarningsMarketsGetDistinctSubjects: one rule, one dataset, one day, two markets, two keys; the whole run
// is stored.
func TestEarningsMarketsGetDistinctSubjects(t *testing.T) {
	t.Parallel()
	ec := func(m string) finding.EarningsCheck {
		return finding.EarningsCheck{Market: m, Day: dayD, Names: 5, Errors: 5}
	}
	got, err := ruleEarningsCoverage(context.Background(), moreInput(&moreProbe{earnings: []finding.EarningsCheck{ec("US"), ec("JP")}}))
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := checkUnique(got); err != nil {
		t.Fatal(err)
	}
	out := &fakeOut{}
	res := build(t, nil, out, nil, okRule("earnings", got...)).Run(context.Background(), checkDay, nil)
	if res.Err != nil || len(out.inserted) != 1 || len(out.inserted[0].Findings) != 2 {
		t.Fatalf("res %+v inserted %+v", res, out.inserted)
	}
}

func TestCandidateVersionKindsGetDistinctSubjects(t *testing.T) {
	t.Parallel()
	p := &moreProbe{runs: []finding.CandidateRun{
		{Day: dayD, Kind: "put", Rows: 1, RuleVersion: "old"}, {Day: dayD, Kind: "call", Rows: 1, RuleVersion: "old"}}}
	got, err := ruleCandidateVersion(context.Background(), moreInput(p))
	if err != nil || len(got) != 2 || checkUnique(got) != nil {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// TestDuplicateKeyRefusedBeforeWrite: a repeated key is refused naming the key, and nothing is stored.
func TestDuplicateKeyRefusedBeforeWrite(t *testing.T) {
	t.Parallel()
	f := finding.Finding{Rule: finding.RuleEarningsCoverage, Dataset: datasetEarnings, Day: dayD, Severity: finding.SeverityWarn}
	out := &fakeOut{}
	res := build(t, nil, out, nil, okRule("a", f, f)).Run(context.Background(), checkDay, nil)
	if res.Err == nil {
		t.Fatal("duplicate key accepted")
	}
	msg := res.Err.Error()
	for _, w := range []string{"duplicate_finding_key", finding.RuleEarningsCoverage, datasetEarnings, string(dayD)} {
		if !strings.Contains(msg, w) {
			t.Errorf("error %q lacks %q", msg, w)
		}
	}
	if len(out.inserted) != 0 {
		t.Fatal("a run was written")
	}
}

// TestPlanAbsentOneDatasetTwoCalendars: a dataset expected under both XNYS and XTKS with no cell on a day that is a
// session day in both gives one finding per calendar, told apart by the calendar id, and the run is stored.
func TestPlanAbsentOneDatasetTwoCalendars(t *testing.T) {
	t.Parallel()
	in := gapInput(&gapCov{}, nil)
	in.Expected = []ExpectedDataset{{datasetCandidate, calUS}, {datasetCandidate, calJP}, {datasetCandidate, calJP}}
	got, err := rulePlanAbsent(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	// XNYS window has 3 days, XTKS 2; 2026-11-24 and 2026-11-25 are in both.
	if len(got) != 5 {
		t.Fatalf("got %d findings: %+v", len(got), got)
	}
	subjects := map[string]int{}
	for _, f := range got {
		subjects[f.Subject]++
	}
	if subjects[calUS] != 3 || subjects[calJP] != 2 {
		t.Fatalf("subjects %v", subjects)
	}
	if err := checkUnique(got); err != nil {
		t.Fatal(err)
	}
	out := &fakeOut{}
	res := build(t, nil, out, nil, okRule("plan", got...)).Run(context.Background(), checkDay, nil)
	if res.Err != nil || len(out.inserted) != 1 || len(out.inserted[0].Findings) != 5 {
		t.Fatalf("res %+v inserted %+v", res, out.inserted)
	}
}
