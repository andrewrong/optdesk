package masterchange_test

import (
	"errors"
	"testing"

	"github.com/andrewrong/optdesk/internal/compute/masterchange"
	"github.com/andrewrong/optdesk/internal/compute/masterchangeapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func TestInvalidInput(t *testing.T) {
	t.Parallel()
	held := sh("ALPHA CORP", "111111101", 100, 100)
	for name, spoil := range map[string]func(*masterchangeapi.Input, *masterchangeapi.Params){
		"periods not ascending": func(in *masterchangeapi.Input, _ *masterchangeapi.Params) {
			in.Quarters[1].Period = in.Quarters[0].Period
		},
		"period not a day": func(in *masterchangeapi.Input, _ *masterchangeapi.Params) { in.Quarters[0].Period = "Q1" },
		"unknown form": func(in *masterchangeapi.Input, _ *masterchangeapi.Params) {
			in.Quarters[0].Filings[0].Form = "10-K"
		},
		"unknown amendment type": func(in *masterchangeapi.Input, _ *masterchangeapi.Params) {
			in.Quarters[0].Filings[0] = amendment(1, "OTHER", held)
		},
		"amendment without a type": func(in *masterchangeapi.Input, _ *masterchangeapi.Params) {
			in.Quarters[0].Filings[0] = amendment(1, "", held)
		},
		"negative shares": func(in *masterchangeapi.Input, _ *masterchangeapi.Params) {
			in.Quarters[0].Filings[0].Rows[0].Amount = -1
		},
		"negative value": func(in *masterchangeapi.Input, _ *masterchangeapi.Params) {
			in.Quarters[0].Filings[0].Rows[0].ValueUSD = -1
		},
		"params not a number": func(_ *masterchangeapi.Input, p *masterchangeapi.Params) { p.AdjustedFloor = "x" },
		"params split range":  func(_ *masterchangeapi.Input, p *masterchangeapi.Params) { p.SplitMinFactor = 1 },
		"params median":       func(_ *masterchangeapi.Input, p *masterchangeapi.Params) { p.MedianMinQuarters = 9 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := masterchangeapi.Input{Quarters: quarters(one(held), one(held))}
			p := masterchange.DefaultParams()
			spoil(&in, &p)
			_, err := masterchange.Compute(in, p)
			var typed contracts.TypedError
			if !errors.As(err, &typed) || typed.Kind() != contracts.Permanent {
				t.Errorf("got %v, want a permanent error", err)
			}
		})
	}
}

// A row without shares holds nothing and has no implied price.
func TestRowWithoutShares(t *testing.T) {
	t.Parallel()
	got := compute(t, masterchangeapi.Input{Quarters: quarters(
		one(sh("ALPHA CORP", "111111101", 100, 100), sh("BETA CORP", "222222101", 0, 50)),
	)})
	if q := got.Quarters[0]; q.V != 100 || len(q.Holdings) != 1 {
		t.Errorf("V %d holdings %+v", q.V, q.Holdings)
	}
}
