package ivhistory

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// contractStart is the first session a reading is expected for.
const contractStart completeness.ObservationDay = "2026-01-01"

// Contract returns the dataset contract of the readings of one instance of the job: the keys it plans (Plan), each
// expected on every session of cal, the calendar of the market of the instance. The bars are fetched by history, so a
// missing day can be backfilled.
func Contract(keys []contracts.ExpectedKey, cal completeness.Calendar) (completeness.Contract, error) {
	subjects := make([]completeness.Subject, 0, len(keys))
	for _, k := range keys {
		subjects = append(subjects, completeness.Subject{ID: k.SubjectKey})
	}
	c := completeness.Contract{
		Dataset:  datasetReadings,
		Scope:    completeness.ScopeMarket,
		Zone:     completeness.ZoneDisplay,
		Class:    completeness.ClassBars,
		Expected: completeness.Expected{Calendar: cal, Frequency: completeness.Daily, Subjects: subjects, Start: contractStart},
		Fetch:    completeness.Fetch{Source: originIbkr, Backfillable: true},
	}
	if err := c.Validate(); err != nil {
		return completeness.Contract{}, fmt.Errorf("ivhistory: %w", err)
	}
	return c, nil
}
