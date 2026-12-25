package computefigures

import (
	"context"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/valuationapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
)

func valuationRun(j contracts.Job) contracts.JobResult {
	var keys []contracts.ExpectedKey
	for _, n := range valuationNames {
		keys = append(keys, keyOf(n, kindUnderlying, vSymbol))
	}
	return j.Run(context.Background(), dayD, keys)
}

func TestUnchangedInputsSkipComputeOfValuation(t *testing.T) {
	// covers: A1
	t.Parallel()
	facts := &vFacts{facts: []contracts.FundamentalFact{{Concept: "Revenues", Unit: "USD", Value: "1"}}}
	fk := &vFakes{std: valuationapi.USGAAP, res: okResult()}
	f := world()
	j := valuationJobOf(t, f, fk.deps(facts, []jobs.WatchEntry{entry(vIssuer, vSymbol)}))
	valuationRun(j)
	wrote := f.inserts
	valuationRun(j)
	if fk.buildCall != 1 || f.inserts != wrote || wrote != 3 {
		t.Fatalf("filings built %d times, %d then %d readings; want one build and 3 readings", fk.buildCall, wrote, f.inserts)
	}
	facts.facts[0].Value = "2"
	valuationRun(j)
	if fk.buildCall != 2 || f.inserts != wrote+3 {
		t.Fatalf("after a changed fact: %d builds, %d readings", fk.buildCall, f.inserts)
	}
}

func TestMissingRequiredInputWaitsForFacts(t *testing.T) {
	// covers: A4
	t.Parallel()
	fk := &vFakes{std: "", res: okResult()}
	j := valuationJobOf(t, world(), fk.deps(&vFacts{}, []jobs.WatchEntry{entry(vIssuer, vSymbol)}))
	res := valuationRun(j)
	if res.Err == nil || res.Err.Kind() != contracts.Retryable || !strings.Contains(res.Err.Error(), "obs.fundamental_fact|"+vIssuer) {
		t.Fatalf("error %v, want to wait for the facts of the issuer", res.Err)
	}
}

func TestUnchangedInputsSkipComputeOfAKeptValuation(t *testing.T) {
	// covers: A1
	t.Parallel()
	facts := &vFacts{facts: []contracts.FundamentalFact{{Concept: "Revenues", Unit: "USD", Value: "1"}}}
	fk := &vFakes{std: valuationapi.USGAAP, res: okResult()}
	f := world()
	j := valuationJobOf(t, f, fk.deps(facts, []jobs.WatchEntry{entry(vIssuer, vSymbol)}))
	valuationRun(j)
	// the changed facts give no filings: the stored ok is kept
	facts.facts[0].Value = "2"
	fk.res = valuationapi.FilingsResult{State: "missing", Reasons: []string{"no_filings"}}
	valuationRun(j)
	wrote := f.inserts
	valuationRun(j)
	if fk.buildCall != 2 || f.inserts != wrote {
		t.Fatalf("filings built %d times, %d new readings; want no build on unchanged facts", fk.buildCall, f.inserts-wrote)
	}
}
