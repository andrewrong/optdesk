package snapshot

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

var _ store.OpenOptionEodCatalogFunc = OpenOptionEodCatalog

// The statement walks the (underlying_id, session_day) index: each step of the recursion jumps to the next
// underlying_id, and the final select takes its greatest session_day, so the rows read grow with the number of
// underlyings, not with the rows of the table. With a bound ($1, the first day) the jump only lands on an underlying
// that has a row on or after it, and that underlying's greatest day is then on or after it too.
const latestHead = `WITH RECURSIVE u AS (
  SELECT (SELECT underlying_id FROM rd.option_eod_r1 `

// latestSinceFirst bounds the first jump; argument: first day.
const latestSinceFirst = `WHERE session_day >= $1 `

// latestFirstOrder takes the smallest underlying_id; ORDER BY .. LIMIT 1 lets the planner stop at the first index entry
// where min() over a view or chunked table would read every row.
const latestFirstOrder = `ORDER BY underlying_id LIMIT 1) AS underlying_id`

// latestStep is the recursive jump from the underlying found last to the next one.
const latestStep = `
  UNION ALL
  SELECT (SELECT underlying_id FROM rd.option_eod_r1 WHERE underlying_id > u.underlying_id `

// latestSinceStep bounds the recursive jump.
const latestSinceStep = `AND session_day >= $1 `

// latestTail reads the greatest day of every underlying found and orders the answer.
const latestTail = `ORDER BY underlying_id LIMIT 1) FROM u WHERE u.underlying_id IS NOT NULL
)
SELECT u.underlying_id, (SELECT e.session_day FROM rd.option_eod_r1 e WHERE e.underlying_id = u.underlying_id ORDER BY e.session_day DESC LIMIT 1)
FROM u WHERE u.underlying_id IS NOT NULL ORDER BY underlying_id`

type catalogStore struct{ db database }

// OpenOptionEodCatalog connects to the database named by dsn and returns the option end-of-day catalog.
// It applies no migration: the schema is made by goose with the role ot_owner.
func OpenOptionEodCatalog(ctx context.Context, dsn string) (store.OptionEodCatalogStore, error) {
	db, err := openDB(ctx, "option_eod_catalog", dsn)
	if err != nil {
		return nil, err
	}
	return &catalogStore{db: db}, nil
}

// OptionEodLatest returns one entry per underlying with a row of session_day on or after since, ordered by
// UnderlyingID. An empty since means no lower bound; a since that is not YYYY-MM-DD is a Permanent error and
// the database is not called. No row gives an empty list and no error.
func (s *catalogStore) OptionEodLatest(ctx context.Context, since contracts.Day) ([]store.OptionEodLatest, error) {
	sql := latestHead + latestFirstOrder + latestStep + latestTail
	var args []any
	if since != "" {
		d, err := parseDay(since)
		if err != nil {
			return nil, err
		}
		sql = latestHead + latestSinceFirst + latestFirstOrder + latestStep + latestSinceStep + latestTail
		args = []any{d}
	}
	out := []store.OptionEodLatest{}
	err := s.db.Select(ctx, sql, args, func(sc scanner) error {
		var id int64
		var day time.Time
		if err := sc.Scan(&id, &day); err != nil {
			return err
		}
		out = append(out, store.OptionEodLatest{UnderlyingID: id, SessionDay: contracts.Day(day.Format(time.DateOnly))})
		return nil
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("option_eod_catalog: select: %w", err))
	}
	return out, nil
}

// Close releases the connections.
func (s *catalogStore) Close() error { return s.db.Close() }
