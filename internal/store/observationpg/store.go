// Package observationpg implements observation.Store and observation.Ledger on PostgreSQL (ops.observation_raw, kept
// for source_absent evidence, and ops.observation_attempt; migration 0077). Presence comes from a Presence. Only
// cmd/ot imports it.
package observationpg

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

var (
	_ observation.Store  = (*Store)(nil)
	_ observation.Ledger = (*Store)(nil)
)

const (
	// upsertSQL arguments: dataset, subject, day, source, fetched_at, status, value, revised, ev_source, ev_from, ev_to.
	// The same (key, source) written again is one row; an older fetch never replaces a newer one.
	upsertSQL = `INSERT INTO ops.observation_raw (dataset, subject, obs_day, source, fetched_at, status, value, revised, ` +
		`ev_source, ev_from, ev_to) VALUES ($1, $2, $3::date, $4, $5, $6, $7, $8, $9, $10::date, $11::date) ` +
		`ON CONFLICT (dataset, subject, obs_day, source) DO UPDATE SET fetched_at = EXCLUDED.fetched_at, ` +
		`status = EXCLUDED.status, value = EXCLUDED.value, revised = EXCLUDED.revised, ev_source = EXCLUDED.ev_source, ` +
		`ev_from = EXCLUDED.ev_from, ev_to = EXCLUDED.ev_to WHERE ops.observation_raw.fetched_at <= EXCLUDED.fetched_at`

	cols = `dataset, subject, obs_day::text, source, fetched_at, status, value, revised, coalesce(ev_source, ''), ` +
		`coalesce(ev_from::text, ''), coalesce(ev_to::text, '')`
	// rawSQL arguments: dataset, subject ('' = all), from, to.
	where  = ` WHERE dataset = $1 AND ($2 = '' OR subject = $2) AND obs_day BETWEEN $3::date AND $4::date ORDER BY subject, obs_day`
	rawSQL = `SELECT ` + cols + ` FROM ops.observation_raw` + where + `, source`

	// attemptSQL arguments: dataset, subject, day, when, next_after, last_error, ev_source, ev_from, ev_to. Evidence
	// is kept when the new attempt brings none.
	attemptSQL = `INSERT INTO ops.observation_attempt (dataset, subject, obs_day, attempts, next_after, last_error, last_at, ` +
		`ev_source, ev_from, ev_to) VALUES ($1, $2, $3::date, 1, $5, $6, $4, $7, $8::date, $9::date) ` +
		`ON CONFLICT (dataset, subject, obs_day) DO UPDATE SET attempts = ops.observation_attempt.attempts + 1, ` +
		`next_after = EXCLUDED.next_after, last_error = EXCLUDED.last_error, last_at = EXCLUDED.last_at, ` +
		`ev_source = coalesce(EXCLUDED.ev_source, ops.observation_attempt.ev_source), ` +
		`ev_from = coalesce(EXCLUDED.ev_from, ops.observation_attempt.ev_from), ` +
		`ev_to = coalesce(EXCLUDED.ev_to, ops.observation_attempt.ev_to)`
	attemptsSQL = `SELECT dataset, subject, obs_day::text, attempts, next_after, last_error, last_at, coalesce(ev_source, ''), ` +
		`coalesce(ev_from::text, ''), coalesce(ev_to::text, '') FROM ops.observation_attempt WHERE dataset = $1 ORDER BY subject, obs_day`
)

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (int64, error)
}

type scanner interface{ Scan(dest ...any) error }

// database is the seam under the store, replaced by a fake in unit tests.
type database interface {
	InTx(ctx context.Context, fn func(execer) error) error
	Select(ctx context.Context, sql string, args []any, scan func(scanner) error) error
	Close() error
}

// Store is the PostgreSQL observation store and ledger.
type Store struct {
	db   database
	pres Presence
}

// Open connects to the database named by dsn; the schema is made by goose.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("observationpg: open: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("observationpg: ping: %w", err)
	}
	return &Store{db: pgDB{pool: pool}}, nil
}

// Close releases the connections.
func (s *Store) Close() error { return s.db.Close() }

func nullIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func evArgs(ev *completeness.Evidence) (src, from, to any) {
	if ev == nil {
		return nil, nil, nil
	}
	return nullIfEmpty(string(ev.Source)), nullIfEmpty(string(ev.From)), nullIfEmpty(string(ev.To))
}

// WriteRaw implements observation.Store: all rows in one transaction, each an upsert by (key, source).
func (s *Store) WriteRaw(ctx context.Context, rows []completeness.Stored) error {
	for _, r := range rows {
		if err := observation.Validate(r); err != nil {
			return err
		}
	}
	if len(rows) == 0 {
		return nil
	}
	err := s.db.InTx(ctx, func(tx execer) error {
		for _, r := range rows {
			es, ef, et := evArgs(r.Evidence)
			if _, err := tx.Exec(ctx, upsertSQL, r.Key.Dataset, r.Key.Subject, string(r.Key.Day), string(r.Source),
				r.FetchedAt.UTC(), string(r.Status), r.Value, r.Revised, es, ef, et); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("observationpg: write raw: %w", err)
	}
	return nil
}

func (s *Store) read(ctx context.Context, sql, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	out := []completeness.Stored{}
	err := s.db.Select(ctx, sql, []any{dataset, subject, string(from), string(to)}, func(sc scanner) error {
		var r completeness.Stored
		var day, src, status, es, ef, et string
		if err := sc.Scan(&r.Key.Dataset, &r.Key.Subject, &day, &src, &r.FetchedAt, &status, &r.Value, &r.Revised, &es, &ef, &et); err != nil {
			return err
		}
		r.Key.Day, r.Source, r.Status = completeness.ObservationDay(day), completeness.Source(src), completeness.Status(status)
		r.FetchedAt = r.FetchedAt.UTC()
		if es != "" {
			r.Evidence = &completeness.Evidence{Source: completeness.Source(es), From: completeness.ObservationDay(ef), To: completeness.ObservationDay(et)}
		}
		out = append(out, r)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("observationpg: read: %w", err)
	}
	return out, nil
}

// Raw implements observation.Store.
func (s *Store) Raw(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	return s.read(ctx, rawSQL, dataset, subject, from, to)
}

// View implements observation.Store: the keys of a dataset that have a usable row in the table a job writes (the Presence
// decides, rd.observation_view_r1 does not), and the source_absent evidence of the raw table. A dataset the Presence
// does not register, or a store without one, has no answer.
func (s *Store) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	return s.viewRegistered(ctx, dataset, subject, from, to)
}

// RecordAttempt implements observation.Ledger.
func (s *Store) RecordAttempt(ctx context.Context, key completeness.Key, when, nextAfter time.Time, lastError string, ev *completeness.Evidence) error {
	if key.Dataset == "" || key.Day == "" {
		return fmt.Errorf("observationpg: attempt needs a dataset and a day")
	}
	es, ef, et := evArgs(ev)
	err := s.db.InTx(ctx, func(tx execer) error {
		_, err := tx.Exec(ctx, attemptSQL, key.Dataset, key.Subject, string(key.Day), when.UTC(), nextAfter.UTC(), lastError, es, ef, et)
		return err
	})
	if err != nil {
		return fmt.Errorf("observationpg: record attempt: %w", err)
	}
	return nil
}

// Attempts implements observation.Ledger.
func (s *Store) Attempts(ctx context.Context, dataset string) ([]observation.Attempt, error) {
	out := []observation.Attempt{}
	err := s.db.Select(ctx, attemptsSQL, []any{dataset}, func(sc scanner) error {
		var a observation.Attempt
		var day, es, ef, et string
		if err := sc.Scan(&a.Key.Dataset, &a.Key.Subject, &day, &a.Attempts, &a.NextAfter, &a.LastError, &a.LastAt, &es, &ef, &et); err != nil {
			return err
		}
		a.Key.Day = completeness.ObservationDay(day)
		a.NextAfter, a.LastAt = a.NextAfter.UTC(), a.LastAt.UTC()
		if es != "" {
			a.Evidence = &completeness.Evidence{Source: completeness.Source(es), From: completeness.ObservationDay(ef), To: completeness.ObservationDay(et)}
		}
		out = append(out, a)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("observationpg: attempts: %w", err)
	}
	return out, nil
}
