package macro_page

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapview"
)

// Design: docs/design/macro-page-v2.md (Stale from the gap definition).

const (
	// seriesDataset is the dataset of the FRED series points; its contracts declare the expected observations.
	seriesDataset = "obs.series_point"
	// staleAfterDays only places the stale_after field of the schema after the data day; it judges nothing.
	staleAfterDays = 1
)

// lateness answers whether a series is stale. It is the gap definition of the store (expected observations minus
// valid stored values, past the contract's publish lag) and no threshold of the page.
type lateness struct {
	overdue map[string][]time.Time // series id -> days of overdue gaps
}

// lateOf reads the gaps of the series dataset up to d. Without a gap reader, or for a dataset with no contract,
// nothing is judged stale.
func lateOf(ctx context.Context, g gapview.Reader, d time.Time) (lateness, error) {
	l := lateness{overdue: map[string][]time.Time{}}
	if g == nil {
		return l, nil
	}
	to := completeness.ObservationDay(d.Format(dayLayout))
	from := completeness.ObservationDay(d.AddDate(0, 0, -groupLookbackDays).Format(dayLayout))
	res, ok, err := g.Dataset(ctx, seriesDataset, from, to)
	if err != nil {
		return l, fmt.Errorf("macro_page: read gaps: %w", err)
	}
	if !ok {
		return l, nil
	}
	for _, gp := range res.Gaps {
		if gp.State != completeness.GapOverdue {
			continue
		}
		day, err := time.Parse(dayLayout, string(gp.Key.Day))
		if err != nil {
			continue
		}
		l.overdue[gp.Key.Subject] = append(l.overdue[gp.Key.Subject], day)
	}
	return l, nil
}

// stale reports whether id has an overdue expected observation after its latest stored day (last is the zero time
// for a series with no value).
func (l lateness) stale(id string, last time.Time) bool {
	for _, day := range l.overdue[id] {
		if day.After(last) {
			return true
		}
	}
	return false
}
