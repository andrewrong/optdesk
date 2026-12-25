package candidate

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// runOfSQL is the newest run of the day, kind and currency: one row, so a reader of one company sees the run
// the readers of the whole day see.
const runOfSQL = `SELECT c.run_id FROM rd.option_candidate_r1 c LEFT JOIN rd.instrument_r1 i ` +
	`ON i.instrument_id = c.instrument_id WHERE c.session_day = $1 AND c.kind = $2 ` +
	`AND COALESCE(NULLIF(btrim(c.currency), ''), NULLIF(btrim(i.currency), ''), '') = $3 ` +
	`ORDER BY c.computed_at DESC, c.run_id DESC LIMIT 1`

var companySQL = `SELECT ` + prefixed("c.", columns) + `, COALESCE(NULLIF(btrim(c.currency), ''), NULLIF(btrim(i.currency), ''), '') ` +
	`FROM rd.option_candidate_r1 c LEFT JOIN rd.instrument_r1 i ON i.instrument_id = c.instrument_id ` +
	`WHERE c.session_day = $1 AND c.kind = $2 AND c.run_id = $3 AND c.underlying_id = ANY($4) ` +
	`ORDER BY c.rank ASC NULLS LAST, c.instrument_id, c.alias, c.run_id`

// CompanyCandidates returns the rows of the underlyings written by the newest run of the day, kind and currency;
// ran is false when the day has no run. Only those rows are read, not the day's table. A zero or bad day or an
// unknown kind is an error.
func (s *Store) CompanyCandidates(ctx context.Context, day contracts.Day, kind, currency string,
	underlyings []int) (rows []store.Candidate, ran bool, err error) {
	d, err := parseDay(day)
	if err != nil {
		return nil, false, err
	}
	if !validKind(kind) {
		return nil, false, permanent(fmt.Errorf("candidate: unknown kind %q", kind))
	}
	run := ""
	err = s.db.Select(ctx, runOfSQL, []any{d, kind, currency}, func(sc scanner) error { return sc.Scan(&run) })
	if err != nil {
		return nil, false, retryable(fmt.Errorf("candidate: select run: %w", err))
	}
	if run == "" {
		return nil, false, nil
	}
	rows = []store.Candidate{}
	err = s.db.Select(ctx, companySQL, []any{d, kind, run, underlyings}, func(sc scanner) error {
		c, cur, err := scanRow(sc)
		if err == nil && cur == currency {
			rows = append(rows, c)
		}
		return err
	})
	if err != nil {
		return nil, false, retryable(fmt.Errorf("candidate: select company: %w", err))
	}
	return rows, true, nil
}
