package fillprogress

import (
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Audit checks the days that are already done. When an expected day of [StartDay, DoneThrough] has no value and is
// not in Skipped, DoneThrough moves back to the expected day before the first such hole (empty when there is none),
// and the empty count and the backoff are cleared. Otherwise p is returned as it is.
func Audit(p Progress, expected, valued []contracts.Day, now time.Time) Progress {
	have, skipped := daySet(valued), daySet(p.Skipped)
	var before contracts.Day
	for _, d := range daysFrom(expected, p.StartDay, "") {
		if d > p.DoneThrough {
			break
		}
		if !have[d] && !skipped[d] {
			p = clearFailures(p)
			p.DoneThrough, p.GapFrom = before, d
			p.EmptyTries, p.EmptyDay, p.EmptyThrough, p.EmptyRuns, p.UpdatedAt = 0, "", "", nil, now
			return p
		}
		before = d
	}
	return p
}
