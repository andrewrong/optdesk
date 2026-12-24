package masterchange_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// covers: A3
func TestEffectiveHoldingsScope(t *testing.T) {
	t.Parallel()
	put := sh("ALPHA CORP", "111111101", 500, 5000)
	put.PutCall = "Put"
	call := sh("BETA CORP", "222222101", 500, 5000)
	call.PutCall = "Call"
	bond := sh("GAMMA CORP", "333333AA1", 1000, 9000)
	bond.AmountType = "PRN"
	got := compute(t, masterchangeapi.Input{
		Quarters: quarters(one(
			sh("ALPHA CORP", "111111101", 10, 100), sh("ALPHA CORP", "111111101", 20, 200),
			sh("DELTA CORP", "444444101", 1, 100), sh("OWN CO", "999999101", 7, 7000),
			put, call, bond,
		)),
		ExcludedCUSIPs: []string{"999999101"},
	})

	q := got.Quarters[0]
	wants := []masterchangeapi.Holding{
		{CUSIP: "111111101", Issuer: "ALPHA CORP", Shares: 30, ValueUSD: 300, Weight: "0.750000"},
		{CUSIP: "444444101", Issuer: "DELTA CORP", Shares: 1, ValueUSD: 100, Weight: "0.250000"},
	}
	if q.V != 400 || len(q.Holdings) != len(wants) {
		t.Fatalf("V %d holdings %+v", q.V, q.Holdings)
	}
	for i, w := range wants {
		if q.Holdings[i] != w {
			t.Errorf("holding %d: got %+v, want %+v", i, q.Holdings[i], w)
		}
	}
}
