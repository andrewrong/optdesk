package fredseries

import (
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// fredSource is the source name of the raw observations this job writes.
const fredSource completeness.Source = "fred"

// checkContract validates the contract lists of the manifest: members of series, a parseable start day when any
// series declares a contract.
func (m manifest) checkContract() error {
	for _, list := range [][]string{m.Monthly, m.Weekly} {
		for _, id := range list {
			if !slices.Contains(m.Series, id) {
				return fmt.Errorf("fredseries: contract id %q is not in series", id)
			}
		}
	}
	if len(m.Monthly)+len(m.Weekly)+len(m.Daily) == 0 {
		return nil
	}
	if _, err := time.Parse(dayLayout, m.ContractStart); err != nil {
		return fmt.Errorf("fredseries: contract_start %q is not a day", m.ContractStart)
	}
	return nil
}

// Contracts returns the dataset contracts of the series of the manifest: daily, weekly and monthly series, all of
// dataset obs.series_point, each expected from contract_start, fetched from FRED by observation period. The maximum
// publish lag is the default of the class (completeness.DefaultMaxPublishLag).
func Contracts() ([]completeness.Contract, error) {
	m, err := parseManifest(manifestBytes)
	if err != nil {
		return nil, err
	}
	return m.contracts(), nil
}

func (m manifest) contracts() []completeness.Contract {
	rows := []struct {
		ids   []string
		freq  completeness.Frequency
		class completeness.Class
	}{
		{m.Daily, completeness.Daily, completeness.ClassFREDDaily},
		{m.Weekly, completeness.Weekly, completeness.ClassFREDWeekly},
		{m.Monthly, completeness.Monthly, completeness.ClassFREDMonthly},
	}
	var out []completeness.Contract
	for _, r := range rows {
		if len(r.ids) == 0 {
			continue
		}
		ids := slices.Clone(r.ids)
		slices.Sort(ids)
		subjects := make([]completeness.Subject, 0, len(ids))
		for _, id := range ids {
			subjects = append(subjects, completeness.Subject{ID: id})
		}
		out = append(out, completeness.Contract{
			Dataset: seriesDatasetID,
			Scope:   completeness.ScopeMarket,
			Zone:    completeness.ZoneDisplay,
			Class:   r.class,
			Expected: completeness.Expected{
				Calendar:  completeness.WeekdayCalendar{},
				Frequency: r.freq,
				Subjects:  subjects,
				Start:     completeness.ObservationDay(m.ContractStart),
			},
			Fetch: completeness.Fetch{Source: fredSource, ByPeriod: true, Backfillable: true},
		})
	}
	return out
}
