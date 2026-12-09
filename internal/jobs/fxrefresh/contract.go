package fxrefresh

import (
	"errors"
	"fmt"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// contractStart is the first session the store is expected to hold a rate for.
const contractStart completeness.ObservationDay = "2026-11-24"

// runKeySubject is the one subject name of the contract and of the run key: the pair as fx_refresh plans and stores
// it ("USDJPY", never "USD.JPY"), so a stored row clears the contract key.
const runKeySubject = "USDJPY"

// Contract is the dataset contract of obs.fx_rate: the daily USD.JPY rate of every day any market has a session, the
// union of the calendars cals (a single one is used as it is), fetched by history from the IBKR midpoint so a missing
// day can be backfilled. The maximum publish lag is the default of the bars class.
func Contract(cals ...completeness.Calendar) (completeness.Contract, error) {
	if len(cals) == 0 {
		return completeness.Contract{}, errors.New("fxrefresh: a contract needs at least one calendar")
	}
	var cal completeness.Calendar = unionCalendar(cals)
	if len(cals) == 1 {
		cal = cals[0]
	}
	c := completeness.Contract{
		Dataset:  datasetID,
		Currency: completeness.JPY,
		Scope:    completeness.ScopeMarket,
		Zone:     completeness.ZoneDisplay,
		Class:    completeness.ClassBars,
		Expected: completeness.Expected{
			Calendar: cal, Frequency: completeness.Daily, Start: contractStart,
			Subjects: []completeness.Subject{{ID: runKeySubject}},
		},
		Fetch: completeness.Fetch{Source: "ibkr_midpoint", Backfillable: true},
	}
	if err := c.Validate(); err != nil {
		return completeness.Contract{}, fmt.Errorf("fxrefresh: %w", err)
	}
	return c, nil
}
