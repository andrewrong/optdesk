package optioncand

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
)

// covers: A4
// The yield of a put is mid / strike x 365 / dte and the yield of a call mid / spot x 365 / dte, not the bid; a spread
// wider than max_spread of the mid blocks both rights.
func TestYieldUsesMidAndRejectsWideSpread(t *testing.T) {
	t.Parallel()
	put := only(t, eval(baseInput())) // strike 100, bid 2.00, ask 2.05, 30 days: mid 2.025
	if put.AnnualizedYield != "0.246375" {
		t.Errorf("put yield %q, want 0.246375 (mid 2.025)", put.AnnualizedYield)
	}
	call := only(t, eval(callInput())) // spot 105
	if call.AnnualizedYield != "0.234643" {
		t.Errorf("call yield %q, want 0.234643 (mid 2.025)", call.AnnualizedYield)
	}

	wide := baseInput()
	wide.Quotes[0].Ask = "2.30" // spread 0.30 over mid 2.15 is above 10%
	wantGate(t, only(t, eval(wide)), "quote", compute.GateBlock, "wide_spread")
	wideCall := callInput()
	wideCall.Quotes[0].Ask = "2.30"
	wantGate(t, only(t, eval(wideCall)), "quote", compute.GateBlock, "wide_spread")

	edge := baseInput()
	edge.Quotes[0].Ask = "2.1" // spread 0.10 over mid 2.05 is under 10%
	wantGate(t, only(t, eval(edge)), "quote", compute.GatePass, "")
}
