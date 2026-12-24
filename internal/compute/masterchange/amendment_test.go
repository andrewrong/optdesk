package masterchange_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// covers: A2
func TestAmendmentChain(t *testing.T) {
	t.Parallel()
	a := sh("ALPHA CORP", "111111101", 100, 1000)
	b := sh("BETA CORP", "222222101", 100, 1000)
	c := sh("GAMMA CORP", "333333101", 100, 2000)
	restated := amendment(1, "RESTATEMENT", a)
	supplement := amendment(2, "NEW HOLDINGS", c)
	supplement.Accession = "a-3"
	got := compute(t, masterchangeapi.Input{Quarters: quarters(
		one(a),
		// Given out of order: the acceptance time decides, not the place in the list.
		[]masterchangeapi.Filing{supplement, restated, original(a, b)},
		one(a, c),
	)})

	q := got.Quarters[1]
	if q.V != 3000 || len(q.Holdings) != 2 {
		t.Fatalf("V %d holdings %+v", q.V, q.Holdings)
	}
	if h := q.Holdings; h[0].CUSIP != "111111101" || h[0].LateDisclosed || h[1].CUSIP != "333333101" || !h[1].LateDisclosed {
		t.Errorf("holdings %+v", q.Holdings)
	}
	if len(q.Changes) != 2 || q.A != "0.000000" {
		t.Errorf("changes %+v A %q", q.Changes, q.A)
	}
	checkChanges(t, q,
		want{"111111", masterchangeapi.ActionUnchanged, "0.000000", ""},
		want{"333333", masterchangeapi.ActionNew, "0.000000", masterchangeapi.ReasonLateDisclosed},
	)
	// The quarter after compares with the supplemented holdings as usual.
	checkChanges(t, got.Quarters[2], want{"333333", masterchangeapi.ActionUnchanged, "0.000000", ""})
}
