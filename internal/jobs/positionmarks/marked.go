package positionmarks

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/mark"
)

// Marked reports whether the marks of day are stored: the main account has a capture, and every account whose newest
// capture holds positions of this job has a row for each of them, at least one with a price.
func (j *job) Marked(ctx context.Context, day contracts.Day) (bool, error) {
	for i, alias := range j.aliases {
		ps, err := j.acct.Positions(ctx, alias, string(day))
		if err != nil {
			return false, fmt.Errorf("positionmarks: read positions: %w", err)
		}
		if ps = newestCapture(ps); len(ps) == 0 {
			if i == 0 {
				return false, nil
			}
			continue
		}
		own := j.ownPositions(ps)
		if len(own) == 0 {
			continue
		}
		prior, err := j.prior(ctx, alias, string(day), ps[0].CaptureID)
		if err != nil {
			return false, fmt.Errorf("positionmarks: read marks: %w", err)
		}
		priced := false
		for _, p := range own {
			row, ok := prior[key(p.CaptureID, p.ConID)]
			if !ok {
				return false, nil
			}
			priced = priced || row.Basis != mark.BasisNone
		}
		if !priced {
			return false, nil
		}
	}
	return true, nil
}
