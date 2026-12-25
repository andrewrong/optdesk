package candidate

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/candidaterange"
)

var _ candidaterange.Reader = (*Store)(nil)

// namedSQL reads the page view of the instrument names, of every type: the reverse of the id to name read.
const namedSQL = `SELECT instrument_id, instrument_type, name FROM rd.instrument_r1 WHERE name = ANY($1) ` +
	`ORDER BY instrument_id`

// usdSQL is true for a row whose derived currency is USD, the rows Candidates reads.
const usdSQL = `COALESCE(NULLIF(btrim(c.currency), ''), NULLIF(btrim(i.currency), ''), '') = 'USD'`

const fromSQL = ` FROM rd.option_candidate_r1 c LEFT JOIN rd.instrument_r1 i ON i.instrument_id = c.instrument_id `

// rangeSQL picks the newest run of each day and kind over all their rows, as newestRun does, then reads only the
// rows of the underlyings of those runs.
var rangeSQL = `WITH newest AS (SELECT DISTINCT ON (c.session_day, c.kind) c.session_day, c.kind, c.run_id` + fromSQL +
	`WHERE c.session_day BETWEEN $1 AND $2 AND c.kind = ANY($3::text[]) AND ` + usdSQL +
	` ORDER BY c.session_day, c.kind, c.computed_at DESC, c.run_id COLLATE "C" DESC) ` +
	`SELECT ` + prefixed("c.", columns) + `, 'USD'` + fromSQL +
	`JOIN newest n ON n.session_day = c.session_day AND n.kind = c.kind AND n.run_id = c.run_id ` +
	`WHERE c.underlying_id = ANY($4) AND ` + usdSQL +
	` ORDER BY c.session_day DESC, array_position($3::text[], c.kind::text), c.rank ASC NULLS LAST, ` +
	`c.instrument_id, c.alias, c.run_id`

// UnderlyingIDs returns the instruments whose name is in names.
func (s *Store) UnderlyingIDs(ctx context.Context, names []string) ([]store.InstrumentName, error) {
	if len(names) == 0 {
		return nil, nil
	}
	var out []store.InstrumentName
	err := s.db.Select(ctx, namedSQL, []any{names}, func(sc scanner) error {
		var n store.InstrumentName
		err := sc.Scan(&n.InstrumentID, &n.Type, &n.Name)
		out = append(out, n)
		return err
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("candidate: select underlying ids: %w", err))
	}
	return out, nil
}

// CandidatesRange reads in one query the rows Candidates gives for the underlyings over the days and kinds. A bad
// day or an unknown kind is an error.
func (s *Store) CandidatesRange(ctx context.Context, from, to contracts.Day, kinds []string,
	underlyings []int) ([]store.Candidate, error) {
	first, err := parseDay(from)
	if err != nil {
		return nil, err
	}
	last, err := parseDay(to)
	if err != nil {
		return nil, err
	}
	for _, k := range kinds {
		if !validKind(k) {
			return nil, permanent(fmt.Errorf("candidate: unknown kind %q", k))
		}
	}
	if len(underlyings) == 0 {
		return nil, nil
	}
	var rows []store.Candidate
	err = s.db.Select(ctx, rangeSQL, []any{first, last, kinds, underlyings}, func(sc scanner) error {
		c, _, err := scanRow(sc)
		rows = append(rows, c)
		return err
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("candidate: select range: %w", err))
	}
	return rows, nil
}
