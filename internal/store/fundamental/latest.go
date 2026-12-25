package fundamental

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// selectLatestSQL is one row per subject: the newest filed day of its facts of the forms, over the view r1.
const selectLatestSQL = `SELECT subject, max(filed)
FROM rd.fundamental_fact_r1
WHERE source = $1 AND subject = ANY($2::text[]) AND form = ANY($3::text[]) AND filed <= $4::text::date
GROUP BY subject`

// LatestQuarterFiled returns, in one read, the newest filed day on or before cutoff of the 10-Q and 10-K facts of
// each subject of the source; a subject with none is absent. The submissions rows have their own form and do not count.
func (s *factStore) LatestQuarterFiled(ctx context.Context, source string, subjects []string, cutoff contracts.Day) (map[string]contracts.Day, error) {
	if _, err := time.Parse(time.DateOnly, string(cutoff)); err != nil {
		return nil, permanent(fmt.Errorf("fundamental: bad cutoff %q: %w", cutoff, err))
	}
	out := map[string]contracts.Day{}
	args := []any{source, subjects, []string{"10-Q", "10-K"}, string(cutoff)}
	err := s.db.Select(ctx, selectLatestSQL, args, func(sc scanner) error {
		var subject string
		var filed time.Time
		if err := sc.Scan(&subject, &filed); err != nil {
			return err
		}
		out[subject] = contracts.Day(filed.Format(time.DateOnly))
		return nil
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("fundamental: latest quarter filed: %w", err))
	}
	return out, nil
}
