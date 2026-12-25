package main

import (
	"slices"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The assembled compute_figures jobs wake a figure by every input it declares, and hold its run back for the bars of
// hv30 only: the others run without them and store what is missing.
func TestAssembledComputeFiguresWakesByMoreThanItGates(t *testing.T) {
	// covers: A2
	t.Parallel()
	compute, _ := assembleInputsWorld(t)
	ratio := contracts.ExpectedKey{DatasetID: "readings.reading", SubjectKey: "market.vix_term_ratio|market|VIXCLS"}
	for id, j := range compute {
		g, ok := j.(interface {
			inputsOf
			Gates(contracts.ExpectedKey) []contracts.ExpectedKey
		})
		if !ok {
			t.Fatalf("%s (%T) does not say what gates its keys", id, j)
		}
		if got := g.Inputs(ratio); len(got) != 2 {
			t.Errorf("%s: Inputs of the ratio = %v, want its two series", id, got)
		}
		if got := g.Gates(ratio); len(got) != 0 {
			t.Errorf("%s: Gates of the ratio = %v, want none", id, got)
		}
		if got, want := g.Gates(hv30Key("MSFT")), g.Inputs(hv30Key("MSFT")); len(got) != 1 || !slices.Equal(got, want) {
			t.Errorf("%s: Gates of hv30 = %v, want its bars %v", id, got, want)
		}
	}
}
