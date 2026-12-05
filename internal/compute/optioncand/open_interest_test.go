package optioncand

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

// covers: A6
// A missing open interest (negative in the quote) blocks no_open_interest and is marked; a captured 0 is a number
// below min_open_interest and blocks low_open_interest.
func TestMissingOpenInterestRejected(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		oi         int
		wantStatus compute.GateStatus
		wantReason string
		wantMark   bool
	}{
		{"missing", -1, compute.GateBlock, "no_open_interest", true},
		{"captured zero", 0, compute.GateBlock, "low_open_interest", false},
		{"below the minimum", 9, compute.GateBlock, "low_open_interest", false},
		{"at the minimum", 10, compute.GatePass, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := baseInput()
			in.Quotes[0].OpenInterest = tc.oi
			put := only(t, eval(in))
			wantGate(t, put, "quote", tc.wantStatus, tc.wantReason)
			if hasMark(put, "no_open_interest") != tc.wantMark {
				t.Errorf("put marks %v, no_open_interest want %v", put.Marks, tc.wantMark)
			}
			cin := callInput()
			cin.Quotes[0].OpenInterest = tc.oi
			call := only(t, eval(cin))
			wantGate(t, call, "quote", tc.wantStatus, tc.wantReason)
			if hasMark(call, "no_open_interest") != tc.wantMark {
				t.Errorf("call marks %v, no_open_interest want %v", call.Marks, tc.wantMark)
			}
		})
	}
}
