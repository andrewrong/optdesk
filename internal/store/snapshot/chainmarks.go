package snapshot

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// selectChainMarksSQL gives, for each underlying, a mark for each of its two newest session days in obs.option_day.
// Both writers of the table set updated_at = now() on every row they change, so the row count, the newest and the sum
// of updated_at change with any write (the sum also when an older transaction commits after a newer one). The
// recursive part steps from underlying to underlying on the index (underlying_id, session_day), so older days are not
// read.
const selectChainMarksSQL = `WITH RECURSIVE u(underlying_id) AS (` +
	`(SELECT underlying_id FROM rd.option_day_r1 ORDER BY underlying_id LIMIT 1) ` +
	`UNION ALL ` +
	`SELECT (SELECT n.underlying_id FROM rd.option_day_r1 n WHERE n.underlying_id > u.underlying_id ` +
	`ORDER BY n.underlying_id LIMIT 1) FROM u WHERE u.underlying_id IS NOT NULL) ` +
	`SELECT u.underlying_id, m.session_day, m.mark FROM u CROSS JOIN LATERAL (` +
	`SELECT d.session_day, count(*)::text || ' ' || max(d.updated_at)::text || ' ' || ` +
	`sum(extract(epoch FROM d.updated_at))::text AS mark ` +
	`FROM rd.option_day_r1 d WHERE d.underlying_id = u.underlying_id AND d.session_day >= COALESCE((` +
	`SELECT p.session_day FROM rd.option_day_r1 p WHERE p.underlying_id = u.underlying_id AND p.session_day < ` +
	`(SELECT max(x.session_day) FROM rd.option_day_r1 x WHERE x.underlying_id = u.underlying_id) ` +
	`ORDER BY p.session_day DESC LIMIT 1), '-infinity'::date) ` +
	`GROUP BY d.session_day) m`

// ChainMarks returns, by underlying id and session day, a text that changes when the chain of that underlying on
// that day is written. It holds the two newest days of each underlying, read with one query.
func (d *dayReader) ChainMarks(ctx context.Context) (map[int64]map[contracts.Day]string, error) {
	out := map[int64]map[contracts.Day]string{}
	err := d.db.Select(ctx, selectChainMarksSQL, nil, func(sc scanner) error {
		var underlying int64
		var day time.Time
		var mark string
		if err := sc.Scan(&underlying, &day, &mark); err != nil {
			return err
		}
		if out[underlying] == nil {
			out[underlying] = map[contracts.Day]string{}
		}
		out[underlying][contracts.Day(day.Format(time.DateOnly))] = mark
		return nil
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("option_day: select chain marks: %w", err))
	}
	return out, nil
}

// ChainMarks is that of the reader of rd.option_day_r1: the marks are by underlying instrument id, as ChainDay is.
func (c *conidDays) ChainMarks(ctx context.Context) (map[int64]map[contracts.Day]string, error) {
	m, ok := c.inner.(interface {
		ChainMarks(context.Context) (map[int64]map[contracts.Day]string, error)
	})
	if !ok {
		return nil, permanent(errors.New("option_day: the reader has no chain marks"))
	}
	return m.ChainMarks(ctx)
}
