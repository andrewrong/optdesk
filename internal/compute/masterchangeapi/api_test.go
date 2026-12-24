package masterchangeapi_test

import (
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchange"
	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
)

// fake keeps the promises of the interface from the other side: one result per quarter, in input order.
func fake(in masterchangeapi.Input, _ masterchangeapi.Params) (masterchangeapi.Result, error) {
	out := masterchangeapi.Result{Version: masterchangeapi.RulesVersion}
	for _, q := range in.Quarters {
		out.Quarters = append(out.Quarters, masterchangeapi.QuarterResult{
			Period: q.Period, Status: masterchangeapi.StatusMissing})
	}
	return out, nil
}

func TestMasterChangeContractBothSides(t *testing.T) {
	t.Parallel()
	in := masterchangeapi.Input{Quarters: []masterchangeapi.Quarter{{Period: "2026-06-30"}, {Period: "2026-09-30"}}}
	for name, f := range map[string]masterchangeapi.Func{"fake": fake, "real": masterchange.Compute} {
		got, err := f(in, masterchange.DefaultParams())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got.Version != "masters_rules_v1" || len(got.Quarters) != 2 ||
			got.Quarters[0].Period != "2026-06-30" || got.Quarters[1].Status != masterchangeapi.StatusMissing {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
