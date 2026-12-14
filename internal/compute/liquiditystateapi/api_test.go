package liquiditystateapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/liquiditystate"
	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

// TestLiquidityStateFuncContract: a fake Func is handed an Input and the caller reads every field of Result.
func TestLiquidityStateFuncContract(t *testing.T) {
	t.Parallel()
	var f api.Func = func(in api.Input) (api.Result, error) {
		return api.Result{State: api.Unavailable, RuleVersion: "v", Gaps: []api.Gap{{Series: api.SOFR, Why: "stale", Day: in.Day}},
			Evidence: []api.Evidence{{Rule: "r", Series: api.SpreadName, Fired: true}}}, nil
	}
	r, err := f(api.Input{Day: "2026-12-10"})
	if err != nil || r.State != api.Unavailable || r.Gaps[0].Day != "2026-12-10" || !r.Evidence[0].Fired {
		t.Fatalf("result %+v err %v", r, err)
	}
}

// TestLiquidityStateEvaluateAssignableToFunc: the implementation satisfies the declared type.
func TestLiquidityStateEvaluateAssignableToFunc(t *testing.T) {
	t.Parallel()
	var _ api.Func = liquiditystate.Evaluate
}
