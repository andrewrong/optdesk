package sectortrendapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
)

// TestComputeFuncContract: the fake sees the input, and the caller reads funds and reasons.
func TestComputeFuncContract(t *testing.T) {
	t.Parallel()
	var trend sectortrendapi.ComputeFunc = func(in sectortrendapi.Input) sectortrendapi.Result {
		var r sectortrendapi.Result
		for _, f := range in.Funds {
			if len(f.Closes) == 0 {
				r.Left = append(r.Left, sectortrendapi.Left{Symbol: f.Symbol, Reason: compute.NoInput})
				continue
			}
			r.Funds = append(r.Funds, sectortrendapi.Fund{Symbol: f.Symbol, State: sectortrendapi.StateRising})
		}
		return r
	}
	got := trend(sectortrendapi.Input{Funds: []blockapi.CloseIn{{Symbol: "XLK", Closes: []string{"1"}}, {Symbol: "SMH"}}})
	if len(got.Funds) != 1 || got.Funds[0].Symbol != "XLK" || got.Funds[0].State != sectortrendapi.StateRising {
		t.Fatalf("funds = %+v", got.Funds)
	}
	if len(got.Left) != 1 || got.Left[0].Symbol != "SMH" || got.Left[0].Reason != compute.NoInput {
		t.Fatalf("left = %+v", got.Left)
	}
}
