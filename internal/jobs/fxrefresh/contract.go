package fxrefresh

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// contractStart is the first session the store is expected to hold a rate for.
const contractStart completeness.ObservationDay = "2026-11-24"

// Contract is the dataset contract of obs.fx_rate: the daily USD.JPY rate of every XNYS session (xnys), fetched by
// history from the IBKR midpoint so a missing day can be backfilled. The maximum publish lag is the default of the
// bars class.
func Contract(xnys completeness.Calendar) (completeness.Contract, error) {
	c := completeness.Contract{
		Dataset:  datasetID,
		Currency: completeness.JPY,
		Scope:    completeness.ScopeMarket,
		Zone:     completeness.ZoneDisplay,
		Class:    completeness.ClassBars,
		Expected: completeness.Expected{
			Calendar: xnys, Frequency: completeness.Daily, Start: contractStart,
			Subjects: []completeness.Subject{{ID: "USD.JPY"}},
		},
		Fetch: completeness.Fetch{Source: "ibkr_midpoint", Backfillable: true},
	}
	if err := c.Validate(); err != nil {
		return completeness.Contract{}, fmt.Errorf("fxrefresh: %w", err)
	}
	return c, nil
}
