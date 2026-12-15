package optioncand

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

// covers: A1
func TestPutMissingOpenInterestAllowed(t *testing.T) {
	t.Parallel()
	in := baseInput()
	in.Quotes[0].OpenInterest = -1
	p := testParams()
	p.AllowMissingOpenInterest = true
	put := only(t, New().Evaluate(in, p))
	if put.Status == "blocked" {
		t.Fatalf("row blocked: %+v", put.Gates)
	}
	if !hasMark(put, "no_open_interest") {
		t.Errorf("marks %v lack no_open_interest", put.Marks)
	}
	if hasMark(put, MarkNotInStrategy) {
		t.Errorf("marks %v: row left the strategy", put.Marks)
	}
	// a captured low value still blocks
	in.Quotes[0].OpenInterest = 3
	low := only(t, New().Evaluate(in, p))
	wantGate(t, low, "quote", compute.GateBlock, "low_open_interest")
}

// covers: A2
func TestBandDeltaMinConfigurable(t *testing.T) {
	t.Parallel()
	in := baseInput()
	in.Quotes[0].Delta = "-0.12"
	def := only(t, eval(in))
	if !hasMark(def, "delta_out:0.12:0.15-0.3") {
		t.Errorf("default marks %v: want delta_out with floor 0.15", def.Marks)
	}
	p := testParams()
	p.BandDeltaMin = "0.10"
	got := only(t, New().Evaluate(in, p))
	for _, m := range got.Marks {
		if len(m) >= 9 && m[:9] == "delta_out" {
			t.Errorf("marks %v: delta_out with band 0.10", got.Marks)
		}
	}
}
