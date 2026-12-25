package cashvalueapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
)

// TestComputeFuncContract: the fake sees the input, and the caller reads a result and a refusal.
func TestComputeFuncContract(t *testing.T) {
	t.Parallel()
	var compute cashvalueapi.ComputeFunc = func(in cashvalueapi.Input) cashvalueapi.Result {
		if in.Price == "" {
			return cashvalueapi.Result{State: cashvalueapi.StateNoValue, Reason: cashvalueapi.ReasonBadPrice}
		}
		return cashvalueapi.Result{State: cashvalueapi.StateOK, ImpliedState: cashvalueapi.StateAbove,
			Neutral: cashvalueapi.Tier{Growth: "0.12", Value: "10.00"}}
	}
	if res := compute(cashvalueapi.Input{Price: "1"}); res.Neutral.Value != "10.00" || res.ImpliedGrowth != "" {
		t.Fatalf("result = %+v", res)
	}
	if res := compute(cashvalueapi.Input{}); res.Reason != cashvalueapi.ReasonBadPrice || res.Neutral.Value != "" {
		t.Fatalf("refusal = %+v", res)
	}
}
