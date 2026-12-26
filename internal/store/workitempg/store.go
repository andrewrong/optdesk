// Package workitempg is the Postgres implementation of workitemapi.Store over pgx. It writes ops.work_item (role
// ot_runner) and reads the view rd.work_item_r1. It reads no wall clock: every stored time is the caller's.
package workitempg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

const (
	insertSQL = `INSERT INTO ops.work_item (dataset_id, subject_key, day, state, attempts, next_try_at, deadline,
  last_try_at, source_reply, first_none_at, last_none_at, input_hash, formula_version)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT (dataset_id, subject_key, day) DO NOTHING`
	updateSQL = `UPDATE ops.work_item SET state = $4, attempts = $5, next_try_at = $6, deadline = $7,
  last_try_at = $8, source_reply = $9, first_none_at = $10,
  last_none_at = $11, input_hash = $12, formula_version = $13
WHERE dataset_id = $1 AND subject_key = $2 AND day = $3`
	selectSQL = `SELECT dataset_id, subject_key, day, state, attempts, next_try_at, deadline, last_try_at,
  source_reply, first_none_at, last_none_at, input_hash, formula_version
FROM rd.work_item_r1`
	getSQL = selectSQL + ` WHERE dataset_id = $1 AND subject_key = $2 AND day = $3`
	// The states are written out so that the planner can use the partial index on the open items.
	dueSQL = selectSQL + ` WHERE state IN ('pending', 'running', 'retry') AND next_try_at <= $1
  AND (state <> 'running' OR deadline < $1)
ORDER BY next_try_at, dataset_id, subject_key, day LIMIT $2`
	unfinishedSQL = selectSQL + ` WHERE state IN ('pending', 'running', 'retry', 'given_up')
  OR (state = 'confirmed_none' AND day >= $1) ORDER BY dataset_id, subject_key, day`
	recordedSQL = `SELECT dataset_id, subject_key, day FROM rd.work_item_r1 WHERE day >= $1`
)

type store struct{ pool *pgxpool.Pool }

// Open connects to the database named by dsn. Insert and Update need the role ot_runner. An empty dsn is an error
// and nothing is dialed. It applies no migration.
func Open(ctx context.Context, dsn string) (workitemapi.Store, error) {
	s, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return s, nil
}

func connect(ctx context.Context, dsn string) (*store, error) {
	if dsn == "" {
		return nil, errors.New("workitempg: open: empty dsn")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("workitempg: open: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("workitempg: ping: %w", err)
	}
	return &store{pool: pool}, nil
}

// Close releases the connections.
func (s *store) Close() error {
	s.pool.Close()
	return nil
}

// Insert adds the items that are not stored yet, all or nothing, and returns how many it added.
func (s *store) Insert(ctx context.Context, items []workitemapi.Item) (int, error) {
	added := 0
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, it := range items {
			n, err := write(ctx, tx, insertSQL, it)
			if err != nil {
				return err
			}
			added += n
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("workitempg: insert: %w", err)
	}
	return added, nil
}

// Update replaces stored items by key in one transaction.
func (s *store) Update(ctx context.Context, items []workitemapi.Item) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, it := range items {
			n, err := write(ctx, tx, updateSQL, it)
			if err != nil {
				return err
			}
			if n == 0 {
				return fmt.Errorf("%s %s %s: not stored", it.DatasetID, it.SubjectKey, it.Day)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("workitempg: update: %w", err)
	}
	return nil
}

// write runs insertSQL or updateSQL for one item and returns the number of rows written.
func write(ctx context.Context, tx pgx.Tx, query string, it workitemapi.Item) (int, error) {
	day, err := time.Parse(time.DateOnly, string(it.Day))
	if err != nil {
		return 0, fmt.Errorf("%s %s: day: %w", it.DatasetID, it.SubjectKey, err)
	}
	at := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return &t
	}
	tag, err := tx.Exec(ctx, query, it.DatasetID, it.SubjectKey, day, string(it.State), it.Attempts, at(it.NextTryAt),
		at(it.Deadline), at(it.LastTryAt), it.SourceReply, at(it.FirstNoneAt),
		at(it.LastNoneAt), orNull(it.InputHash), orNull(it.FormulaVersion))
	if err != nil {
		return 0, fmt.Errorf("%s %s %s: %w", it.DatasetID, it.SubjectKey, it.Day, err)
	}
	return int(tag.RowsAffected()), nil
}

// orNull is v, or NULL for its zero value.
func orNull[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

// Get returns the item of a key.
func (s *store) Get(ctx context.Context, key workitemapi.Key) (workitemapi.Item, bool, error) {
	items, err := s.query(ctx, getSQL, key.DatasetID, key.SubjectKey, string(key.Day))
	if err != nil {
		return workitemapi.Item{}, false, fmt.Errorf("workitempg: get %s %s %s: %w",
			key.DatasetID, key.SubjectKey, key.Day, err)
	}
	if len(items) == 0 {
		return workitemapi.Item{}, false, nil
	}
	return items[0], true, nil
}

// Due returns at most limit open items that are due at now.
func (s *store) Due(ctx context.Context, now time.Time, limit int) ([]workitemapi.Item, error) {
	items, err := s.query(ctx, dueSQL, now, limit)
	if err != nil {
		return nil, fmt.Errorf("workitempg: due: %w", err)
	}
	return items, nil
}

// Recorded returns the keys of the items of every state whose day is not before since. Like Unfinished it is for
// the data health page and not part of workitemapi.Store.
func (s *store) Recorded(ctx context.Context, since contracts.Day) ([]workitemapi.Key, error) {
	rows, err := s.pool.Query(ctx, recordedSQL, string(since))
	if err != nil {
		return nil, fmt.Errorf("workitempg: recorded: %w", err)
	}
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (workitemapi.Key, error) {
		var k workitemapi.Key
		var day time.Time
		err := row.Scan(&k.DatasetID, &k.SubjectKey, &day)
		k.Day = contracts.Day(day.Format(time.DateOnly))
		return k, err
	})
	if err != nil {
		return nil, fmt.Errorf("workitempg: recorded: %w", err)
	}
	return keys, nil
}

// Unfinished returns the open items, those given up and those confirmed without data whose day is not before since.
// It is not part of workitemapi.Store: only the data health page, which reads with the pages role, lists them.
func (s *store) Unfinished(ctx context.Context, since contracts.Day) ([]workitemapi.Item, error) {
	items, err := s.query(ctx, unfinishedSQL, string(since))
	if err != nil {
		return nil, fmt.Errorf("workitempg: unfinished: %w", err)
	}
	return items, nil
}

func (s *store) query(ctx context.Context, query string, args ...any) ([]workitemapi.Item, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanItem)
}

func scanItem(row pgx.CollectableRow) (workitemapi.Item, error) {
	var it workitemapi.Item
	var day time.Time
	var state string
	var next, deadline, last, firstNone, lastNone *time.Time
	var hash *string
	var version *int
	err := row.Scan(&it.DatasetID, &it.SubjectKey, &day, &state, &it.Attempts, &next, &deadline, &last,
		&it.SourceReply, &firstNone, &lastNone, &hash, &version)
	if err != nil {
		return it, err
	}
	at := func(t *time.Time) time.Time {
		if t == nil {
			return time.Time{}
		}
		return t.UTC()
	}
	it.Day, it.State = contracts.Day(day.Format(time.DateOnly)), workitemapi.State(state)
	it.NextTryAt, it.Deadline, it.LastTryAt, it.FirstNoneAt = at(next), at(deadline), at(last), at(firstNone)
	it.LastNoneAt = at(lastNone)
	if hash != nil {
		it.InputHash = *hash
	}
	if version != nil {
		it.FormulaVersion = *version
	}
	return it, nil
}
