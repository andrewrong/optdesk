package optioncand

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

// covers: A5
// A crossed quote, a mid that is not above 0 and a put mid below intrinsic value minus 1% of the strike are bad_quote.
func TestQuoteSanityRejectsCrossedAndBelowIntrinsic(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name           string
		spot, bid, ask string
		tolerance      string
		wantStatus     compute.GateStatus
		wantReason     string
		callToo        bool
	}{
		{name: "crossed", spot: "110", bid: "2.10", ask: "2.00", wantStatus: compute.GateBlock, wantReason: "bad_quote", callToo: true},
		{name: "locked is fine", spot: "110", bid: "2.00", ask: "2.00", wantStatus: compute.GatePass, callToo: true},
		{name: "negative ask", spot: "110", bid: "1.00", ask: "-1.00", wantStatus: compute.GateBlock, wantReason: "bad_quote", callToo: true},
		{name: "below intrinsic less tolerance", spot: "90", bid: "8.80", ask: "9.00", wantStatus: compute.GateBlock, wantReason: "bad_quote"},
		{name: "exactly intrinsic less tolerance", spot: "90", bid: "8.95", ask: "9.05", wantStatus: compute.GatePass},
		{name: "above intrinsic", spot: "90", bid: "10.00", ask: "10.10", wantStatus: compute.GatePass},
		{name: "wider tolerance", spot: "90", bid: "8.80", ask: "9.00", tolerance: "0.05", wantStatus: compute.GatePass},
		{name: "out of the money needs no intrinsic", spot: "110", bid: "0.05", ask: "0.05", wantStatus: compute.GatePass},
		{name: "no spot, no intrinsic test", spot: "", bid: "8.80", ask: "9.00", wantStatus: compute.GatePass},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := testParams()
			p.SanityTolerancePct = tc.tolerance
			in := baseInput() // put, strike 100
			in.Spot = tc.spot
			in.Quotes[0].Bid, in.Quotes[0].Ask = tc.bid, tc.ask
			wantGate(t, only(t, New().Evaluate(in, p)), "quote", tc.wantStatus, tc.wantReason)
			if !tc.callToo {
				return
			}
			cin := callInput() // call: the intrinsic test is for puts only
			cin.Quotes[0].Bid, cin.Quotes[0].Ask = tc.bid, tc.ask
			wantGate(t, only(t, New().Evaluate(cin, p)), "quote", tc.wantStatus, tc.wantReason)
		})
	}
}
