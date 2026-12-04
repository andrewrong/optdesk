package barsrefresh

import (
	"fmt"
	"slices"

	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// contractStart is the first session the store is expected to hold a bar for; earlier days are not a gap
// (docs/design/data-completeness.md, Decision 3: a contract is bounded by a start day).
const contractStart completeness.ObservationDay = "2026-11-24"

// Contracts returns the dataset contracts of obs.price_bar: one per session calendar, each with the subjects of
// that calendar (the key of every watch entry, [[index]] and [[stock]] of the job, as Plan gives them). cal gives
// the session calendar of an id (XNYS or XTKS). A bar is fetched by history, so a missing day can be backfilled;
// the maximum publish lag is the default of the bars class.
func Contracts(entries []jobs.WatchEntry, cal func(calendarID string) completeness.Calendar) ([]completeness.Contract, error) {
	m, err := DefaultManifest()
	if err != nil {
		return nil, err
	}
	byCal := map[string][]string{}
	add := func(key, currency string) {
		id := calendarOf(currency)
		if !slices.Contains(byCal[id], key) {
			byCal[id] = append(byCal[id], key)
		}
	}
	for _, e := range entries {
		key := e.Issuer
		if key == "" {
			key = "sym:" + e.Contract.Symbol
		}
		add(key, e.Contract.Currency)
	}
	for _, ix := range m.Indexes {
		add(indexPrefix+ix.Symbol, ix.Currency)
	}
	for _, s := range m.Stocks {
		add(stockPrefix+s.Symbol, s.Currency)
	}
	var out []completeness.Contract
	for _, id := range []string{"XNYS", "XTKS"} {
		keys := byCal[id]
		if len(keys) == 0 {
			continue
		}
		slices.Sort(keys)
		c := barContract(id, cal(id), keys)
		if err := c.Validate(); err != nil {
			return nil, fmt.Errorf("barsrefresh: %w", err)
		}
		out = append(out, c)
	}
	return out, nil
}

func barContract(id string, cal completeness.Calendar, keys []string) completeness.Contract {
	subjects := make([]completeness.Subject, 0, len(keys))
	for _, k := range keys {
		subjects = append(subjects, completeness.Subject{ID: k})
	}
	currency := completeness.USD
	if id == "XTKS" {
		currency = completeness.JPY
	}
	return completeness.Contract{
		Dataset:  datasetID,
		Currency: currency,
		Scope:    completeness.ScopeMarket,
		Zone:     completeness.ZoneDisplay,
		Class:    completeness.ClassBars,
		Expected: completeness.Expected{Calendar: cal, Frequency: completeness.Daily, Subjects: subjects, Start: contractStart},
		Fetch:    completeness.Fetch{Source: sourceIbkr, Backfillable: true},
	}
}
