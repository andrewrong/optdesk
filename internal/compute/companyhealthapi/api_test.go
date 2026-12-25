package companyhealthapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
)

// TestComputeFuncContract: the fake sees the input, and the caller reads the counts and items.
func TestComputeFuncContract(t *testing.T) {
	t.Parallel()
	var compute companyhealthapi.ComputeFunc = func(in companyhealthapi.Input) companyhealthapi.Result {
		item := companyhealthapi.Item{Key: companyhealthapi.ItemPriceFairTop, State: companyhealthapi.StateNoData, Reason: "price"}
		if in.Price != "" {
			item = companyhealthapi.Item{Key: companyhealthapi.ItemPriceFairTop, State: companyhealthapi.StatePass}
		}
		a := companyhealthapi.Aspect{Key: companyhealthapi.AspectValuation, Items: []companyhealthapi.Item{item}}
		if item.State == companyhealthapi.StatePass {
			a.Passed, a.Judged = 1, 1
		}
		return companyhealthapi.Result{Aspects: []companyhealthapi.Aspect{a}}
	}
	if a := compute(companyhealthapi.Input{Price: "1"}).Aspects[0]; a.Passed != 1 || a.Judged != 1 {
		t.Fatalf("aspect = %+v", a)
	}
	if a := compute(companyhealthapi.Input{}).Aspects[0]; a.Judged != 0 || a.Items[0].Reason != "price" {
		t.Fatalf("aspect without price = %+v", a)
	}
}
