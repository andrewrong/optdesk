package home_household

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/gapview"
)

const (
	gapReasonMissing = "missing_input" // a reason of the page schema; the schema does not change
)

// GapView is the store's answer to "what is missing" for a dataset with a contract; ok is false without one.
type GapView interface {
	Dataset(ctx context.Context, dataset string, from, to completeness.ObservationDay) (gapview.Result, bool, error)
}

// addGaps lists on the card the gaps of the accounts of the book, as completeness.Gaps returns them, and sets the
// run status to partial. Abandoned keys (the source does not publish them) are not gaps to show. It does nothing
// without a gap view or a dataset, and for a dataset with no contract.
func (c Config) addGaps(ctx context.Context, d *doc, day time.Time) error {
	if c.Gaps == nil || c.GapDataset == "" {
		return nil
	}
	to := completeness.ObservationDay(day.Format(dayLayout))
	from := completeness.ObservationDay(day.AddDate(0, 0, -sessionLookback).Format(dayLayout))
	res, ok, err := c.Gaps.Dataset(ctx, c.GapDataset, from, to)
	if err != nil {
		return fmt.Errorf("home_household: read gaps: %w", err)
	}
	if !ok {
		return nil
	}
	if res.DataDate != "" {
		d.Card.DataTimesText = textDataDay + string(res.DataDate)
	}
	aliases := c.Aliases
	if len(aliases) == 0 {
		aliases = []string{c.Alias}
	}
	for _, g := range res.Gaps {
		if g.State == completeness.GapAbandoned || !slices.Contains(aliases, g.Key.Subject) {
			continue
		}
		format := textGapMissing
		if g.State == completeness.GapOverdue {
			format = textGapOverdue
		}
		d.Card.Gaps = append(d.Card.Gaps, gapJSON{Reason: gapReasonMissing, Text: fmt.Sprintf(format, g.Key.Subject, g.Key.Day)})
		if d.RunStatus == "ok" {
			d.RunStatus = "partial"
		}
	}
	return nil
}
