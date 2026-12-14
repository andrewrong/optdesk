package liquidityflowapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/liquidityflow"
	"github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
)

// TestLiquidityFlowFuncContract: a fake Func is handed an Input and the caller reads every field of Result.
func TestLiquidityFlowFuncContract(t *testing.T) {
	t.Parallel()
	var f liquidityflowapi.Func = func(in liquidityflowapi.Input) liquidityflowapi.Result {
		return liquidityflowapi.Result{
			Available: true, FormulaVersion: liquidityflowapi.FormulaVersion, ReserveChange: 5,
			Terms:    []liquidityflowapi.Term{{Name: "x", Series: liquidityflowapi.WALCL, Sign: 1, Contribution: 5}},
			Residual: 0, Reliable: true, MaxResidualRatio: in.MaxResidualRatio, Sentence: "s",
			Gaps: []liquidityflowapi.Gap{{Series: liquidityflowapi.WLFN, Week: "cur", Why: "missing"}},
		}
	}
	r := f(liquidityflowapi.Input{MaxResidualRatio: 0.25})
	if !r.Available || r.Terms[0].Contribution != 5 || r.MaxResidualRatio != 0.25 || r.Gaps[0].Why != "missing" {
		t.Fatalf("result %+v", r)
	}
}

// TestLiquidityFlowExplainAssignableToFunc: the implementation satisfies the declared type.
func TestLiquidityFlowExplainAssignableToFunc(t *testing.T) {
	t.Parallel()
	var _ liquidityflowapi.Func = liquidityflow.Explain
}
