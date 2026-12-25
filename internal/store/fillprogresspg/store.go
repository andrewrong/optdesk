// Package fillprogresspg is the Postgres implementation of fillprogressapi.Store over pgx. It writes ops.fill_progress
// (role ot_runner) and reads the view rd.fill_progress_r1. It reads no wall clock: every stored time is the caller's.
package fillprogresspg

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogressapi"
)

const (
	upsertSQL = `INSERT INTO ops.fill_progress (dataset_id, subject_key, start_day, done_through, gap_from, empty_tries,
  empty_day, empty_through, skipped, tried_through, last_try_at, next_try_at, fail_count, last_error, updated_at,
  new_tried_through, new_next_try_at, new_fail_count, empty_runs)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
ON CONFLICT (dataset_id, subject_key) DO UPDATE SET
  start_day = EXCLUDED.start_day, done_through = EXCLUDED.done_through, gap_from = EXCLUDED.gap_from,
  empty_tries = EXCLUDED.empty_tries, empty_day = EXCLUDED.empty_day,
  empty_through = EXCLUDED.empty_through, skipped = EXCLUDED.skipped,
  tried_through = EXCLUDED.tried_through, last_try_at = EXCLUDED.last_try_at, next_try_at = EXCLUDED.next_try_at,
  fail_count = EXCLUDED.fail_count, last_error = EXCLUDED.last_error, updated_at = EXCLUDED.updated_at,
  new_tried_through = EXCLUDED.new_tried_through, new_next_try_at = EXCLUDED.new_next_try_at,
  new_fail_count = EXCLUDED.new_fail_count, empty_runs = EXCLUDED.empty_runs`
	listSQL = `SELECT dataset_id, subject_key, start_day, done_through, gap_from, empty_tries, empty_day, empty_through,
  skipped, tried_through, last_try_at, next_try_at, fail_count, last_error, updated_at,
  new_tried_through, new_next_try_at, new_fail_count, empty_runs
FROM rd.fill_progress_r1 WHERE dataset_id = $1 ORDER BY subject_key`
)

// emptyRun is one element of the column empty_runs.
type emptyRun struct {
	From    contracts.Day `json:"from"`
	Through contracts.Day `json:"through"`
	Tries   int           `json:"tries"`
	Day     contracts.Day `json:"day"`
	At      time.Time     `json:"at"`
}

type store struct{ pool *pgxpool.Pool }

// Open connects to the database named by dsn. Put needs the role ot_runner. An empty dsn is an error and nothing is
// dialed. It applies no migration.
func Open(ctx context.Context, dsn string) (fillprogressapi.Store, error) {
	if dsn == "" {
		return nil, errors.New("fillprogresspg: open: empty dsn")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("fillprogresspg: open: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("fillprogresspg: ping: %w", err)
	}
	return &store{pool: pool}, nil
}

// Close releases the connections.
func (s *store) Close() error {
	s.pool.Close()
	return nil
}

// Put upserts the rows by primary key in one transaction.
func (s *store) Put(ctx context.Context, rows []fillprogressapi.Progress) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		for _, p := range rows {
			args, err := upsertArgs(p)
			if err == nil {
				_, err = tx.Exec(ctx, upsertSQL, args...)
			}
			if err != nil {
				return fmt.Errorf("%s %s: %w", p.DatasetID, p.SubjectKey, err)
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("fillprogresspg: put: %w", err)
	}
	return nil
}

// List returns the rows of one dataset, ordered by subject key.
func (s *store) List(ctx context.Context, datasetID string) ([]fillprogressapi.Progress, error) {
	rows, err := s.pool.Query(ctx, listSQL, datasetID)
	if err != nil {
		return nil, fmt.Errorf("fillprogresspg: list %s: %w", datasetID, err)
	}
	out, err := pgx.CollectRows(rows, scanProgress)
	if err != nil {
		return nil, fmt.Errorf("fillprogresspg: list %s: %w", datasetID, err)
	}
	return out, nil
}

// upsertArgs turns the unset days and times of p into NULL.
func upsertArgs(p fillprogressapi.Progress) ([]any, error) {
	var bad error
	day := func(d contracts.Day) *time.Time {
		if d == "" {
			return nil
		}
		t, err := time.Parse(time.DateOnly, string(d))
		bad = errors.Join(bad, err)
		return &t
	}
	at := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return &t
	}
	skipped := make([]time.Time, 0, len(p.Skipped)) // a nil slice would be written as NULL
	for _, d := range p.Skipped {
		t, err := time.Parse(time.DateOnly, string(d))
		bad = errors.Join(bad, err)
		skipped = append(skipped, t)
	}
	runs := make([]emptyRun, 0, len(p.EmptyRuns)) // a nil slice would be written as null
	for _, r := range p.EmptyRuns {
		runs = append(runs, emptyRun(r))
	}
	args := []any{p.DatasetID, p.SubjectKey, day(p.StartDay), day(p.DoneThrough), day(p.GapFrom), p.EmptyTries,
		day(p.EmptyDay), day(p.EmptyThrough), skipped, day(p.TriedThrough), at(p.LastTryAt), at(p.NextTryAt), p.FailCount, p.LastError,
		p.UpdatedAt, day(p.NewTriedThrough), at(p.NewNextTryAt), p.NewFailCount, runs}
	return args, bad
}

func scanProgress(row pgx.CollectableRow) (fillprogressapi.Progress, error) {
	var p fillprogressapi.Progress
	var start, done, gap, emptyDay, emptyThrough, tried, lastTry, nextTry, newTried, newNextTry *time.Time
	var skipped []time.Time
	var runs []emptyRun
	err := row.Scan(&p.DatasetID, &p.SubjectKey, &start, &done, &gap, &p.EmptyTries, &emptyDay, &emptyThrough, &skipped,
		&tried,
		&lastTry, &nextTry, &p.FailCount, &p.LastError, &p.UpdatedAt,
		&newTried, &newNextTry, &p.NewFailCount, &runs)
	if err != nil {
		return p, err
	}
	day := func(t *time.Time) contracts.Day {
		if t == nil {
			return ""
		}
		return contracts.Day(t.Format(time.DateOnly))
	}
	at := func(t *time.Time) time.Time {
		if t == nil {
			return time.Time{}
		}
		return t.UTC()
	}
	p.StartDay, p.DoneThrough, p.GapFrom, p.TriedThrough = day(start), day(done), day(gap), day(tried)
	p.EmptyDay, p.EmptyThrough = day(emptyDay), day(emptyThrough)
	p.NewTriedThrough, p.NewNextTryAt = day(newTried), at(newNextTry)
	for _, t := range skipped {
		p.Skipped = append(p.Skipped, day(&t))
	}
	for _, r := range runs {
		r.At = r.At.UTC()
		p.EmptyRuns = append(p.EmptyRuns, fillprogressapi.EmptyRun(r))
	}
	p.LastTryAt, p.NextTryAt, p.UpdatedAt = at(lastTry), at(nextTry), p.UpdatedAt.UTC()
	return p, nil
}
