// Package barpg is the bar store over pgx for the DSN line OT_PG_DSN_BAR (role ot_w_bar): the writer of obs.price_bar
// and obs.fx_rate, and the reader of the views rd.price_bar_r1 and rd.fx_rate_r1
// (docs/design/market-bars.md Decisions 4 and 8). It imports contracts and the interface package internal/store/bar (for bar.FxWriteCount); its test asserts
// that *Store satisfies bar.BarStore. obs.price_bar is upserted by UpsertPriceBars (docs/design/data-repair-bars.md
// Decisions 5 and 6) and obs.fx_rate by UpsertFxRates (docs/design/data-repair-fx.md Decisions 3 and 4). No statement of
// this package deletes a row.
package barpg

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/shared"
)

// The price bar and InsertFxRates statements append: a key that exists is left as it is and adds nothing.
const (
	// insertPriceBarSQL arguments: instrument_id, session_day, basis, adjust_epoch, open, high, low, close, volume,
	// currency, source, received_at.
	insertPriceBarSQL = `INSERT INTO obs.price_bar (instrument_id, session_day, basis, adjust_epoch, open, high, low, ` +
		`close, volume, currency, source, received_at) ` +
		`VALUES ($1, $2::date, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) ON CONFLICT DO NOTHING`
	// insertFxRateSQL arguments: pair, rate_day, rate, source, received_at, quoted_at.
	insertFxRateSQL = `INSERT INTO obs.fx_rate (pair, rate_day, rate, source, received_at, quoted_at) ` +
		`VALUES ($1, $2::date, $3, $4, $5, $6) ON CONFLICT DO NOTHING`
)

// upsertFxRateSQL arguments: pair, rate_day, rate, source, received_at, quoted_at, written_by. A stored row is replaced
// when its rate (numeric equality), source or status differs, or when an intraday value sits in it (the end-of-day
// value is final: it takes the row even when equal, and nothing intraday takes it back); received_at and the key are
// never set.
// barRankWins and fxRankWins hold the incoming row to the same rank or higher than the stored one, by the text[]
// argument ($13, $8) that lists the sources of the dataset, highest first; a source absent from it ranks last.
const (
	barRankWins = `COALESCE(array_position($13::text[], EXCLUDED.source), 1000) <= ` +
		`COALESCE(array_position($13::text[], obs.price_bar.source), 1000)`
	fxRankWins = `COALESCE(array_position($8::text[], EXCLUDED.source), 1000) <= ` +
		`COALESCE(array_position($8::text[], obs.fx_rate.source), 1000)`
)

const upsertFxRateSQL = `INSERT INTO obs.fx_rate (pair, rate_day, rate, source, received_at, quoted_at, status, updated_at, written_by) ` +
	`VALUES ($1, $2::date, $3::numeric, $4, $5, $6, 'ok', now(), $7) ON CONFLICT (pair, rate_day) DO UPDATE SET ` +
	`rate = EXCLUDED.rate, source = EXCLUDED.source, status = 'ok', quoted_at = EXCLUDED.quoted_at, updated_at = now(), ` +
	`written_by = $7 WHERE ((obs.fx_rate.rate, obs.fx_rate.source, obs.fx_rate.status) ` +
	`IS DISTINCT FROM (EXCLUDED.rate, EXCLUDED.source, EXCLUDED.status) ` +
	`OR obs.fx_rate.written_by LIKE 'fx_intraday:%') AND ` + fxRankWins + ` RETURNING pair`

// upsertFxIntradaySQL arguments as upsertFxRateSQL. The row of the day is replaced by the newest mid and its quote
// instant whenever it is absent or was last written by an intraday run; a row written by anything else (the
// end-of-day job, a repair, a fill) is left alone.
const upsertFxIntradaySQL = `INSERT INTO obs.fx_rate (pair, rate_day, rate, source, received_at, quoted_at, status, updated_at, written_by) ` +
	`VALUES ($1, $2::date, $3::numeric, $4, $5, $6, 'ok', now(), $7) ON CONFLICT (pair, rate_day) DO UPDATE SET ` +
	`rate = EXCLUDED.rate, source = EXCLUDED.source, status = 'ok', quoted_at = EXCLUDED.quoted_at, updated_at = now(), ` +
	`written_by = $7 WHERE obs.fx_rate.written_by LIKE 'fx_intraday:%' RETURNING pair`

// upsertPriceBarSQL arguments: instrument_id, session_day, basis, open, high, low, close, volume, currency, source,
// received_at, written_by. A stored row is replaced only when its prices, volume (numeric equality), currency, source or
// status differs; received_at, the key and adjust_epoch are never set. The $13th argument is the source order of the
// dataset (highest first, from shared.SourceRanks): a row never replaces a stored row of a higher-ranked source (it
// counts as unchanged); a row replaces one of the same or a lower rank.
const priceBarWriteSQL = `INSERT INTO obs.price_bar (instrument_id, session_day, basis, open, high, low, close, volume, ` +
	`currency, source, received_at, status, updated_at, written_by) ` +
	`VALUES ($1, $2::date, $3, $4::numeric, $5::numeric, $6::numeric, $7::numeric, $8::numeric, $9, $10, $11, 'ok', now(), $12) ` +
	`ON CONFLICT (instrument_id, basis, session_day) DO UPDATE SET open = EXCLUDED.open, high = EXCLUDED.high, ` +
	`low = EXCLUDED.low, close = EXCLUDED.close, volume = EXCLUDED.volume, currency = EXCLUDED.currency, ` +
	`source = EXCLUDED.source, status = 'ok', updated_at = now(), written_by = $12 ` +
	`WHERE (obs.price_bar.open, obs.price_bar.high, obs.price_bar.low, obs.price_bar.close, obs.price_bar.volume, ` +
	`obs.price_bar.currency, obs.price_bar.source, obs.price_bar.status) ` +
	`IS DISTINCT FROM (EXCLUDED.open, EXCLUDED.high, EXCLUDED.low, EXCLUDED.close, EXCLUDED.volume, EXCLUDED.currency, ` +
	`EXCLUDED.source, EXCLUDED.status)`

const (
	upsertPriceBarSQL = priceBarWriteSQL +
		` AND ` + barRankWins + ` RETURNING instrument_id`
	// replacePriceBarSQL has the arguments of upsertPriceBarSQL and no source rule: a differing row replaces the
	// stored one of the key whatever the source of either.
	replacePriceBarSQL = priceBarWriteSQL + ` RETURNING instrument_id`
)

// execer runs one statement inside a transaction and reports the rows it added.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (int64, error)
}

// scanner reads the columns of the current row.
type scanner interface {
	Scan(dest ...any) error
}

// database is the seam under the store: the one place pgx is touched, replaced by a fake in unit tests.
type database interface {
	// InTx runs fn in one transaction: committed when fn returns nil, rolled back otherwise.
	InTx(ctx context.Context, fn func(execer) error) error
	// Select runs a query and calls scan once per row, in the order the database returns them.
	Select(ctx context.Context, sql string, args []any, scan func(scanner) error) error
	Close() error
}

// Store is the bar store: the writers and readers of obs.price_bar and obs.fx_rate.
type Store struct {
	db    database
	ranks shared.SourceRanks // the zero value means the compiled-in source_rank.toml
}

// WithSourceRanks returns a store that picks the source of a row by r instead of the compiled-in order.
func (s *Store) WithSourceRanks(r shared.SourceRanks) *Store { return &Store{db: s.db, ranks: r} }

// order is the source order of the dataset from the configured ranks.
func (s *Store) order(dataset string) ([]string, error) {
	r := s.ranks
	if r.IsZero() {
		var err error
		if r, err = shared.DefaultSourceRanks(); err != nil {
			return nil, permanent(fmt.Errorf("barpg: %w", err))
		}
	}
	return r.Order(dataset), nil
}

// Open connects to the database named by dsn. It applies no migration: the schema is made by goose with the role
// ot_owner.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, permanent(fmt.Errorf("barpg: open: %w", err))
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, retryable(fmt.Errorf("barpg: ping: %w", err))
	}
	return &Store{db: pgDB{pool: pool}}, nil
}

// Close releases the connections.
func (s *Store) Close() error { return s.db.Close() }

// insertAll runs one statement per row in one transaction (all or none) and returns the rows added. An empty input
// makes no database call.
func insertAll[R any](ctx context.Context, db database, sql string, rows []R, argsOf func(R) []any, what string) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	inserted := 0
	err := db.InTx(ctx, func(tx execer) error {
		inserted = 0
		for _, r := range rows {
			n, err := tx.Exec(ctx, sql, argsOf(r)...)
			if err != nil {
				return err
			}
			inserted += int(n)
		}
		return nil
	})
	if err != nil {
		return 0, wrap(err, what)
	}
	return inserted, nil
}

// InsertPriceBars writes the rows in one transaction (all or none) and returns the number inserted; a key that
// exists adds none. An empty input makes no database call.
func (s *Store) InsertPriceBars(ctx context.Context, rows []contracts.PriceBar) (int, error) {
	return insertAll(ctx, s.db, insertPriceBarSQL, rows, func(r contracts.PriceBar) []any {
		return []any{int64(r.InstrumentID), r.SessionDay.Format(time.DateOnly), string(r.Basis), int32(r.AdjustEpoch),
			r.Open, r.High, r.Low, r.Close, r.Volume, r.Currency, string(r.Source), r.ReceivedAt}
	}, "insert price bars")
}

// InsertFxRates writes the rows in one transaction and returns the number inserted; a key that exists adds none.
// An empty input makes no database call.
func (s *Store) InsertFxRates(ctx context.Context, rows []contracts.FxRate) (int, error) {
	return insertAll(ctx, s.db, insertFxRateSQL, rows, func(r contracts.FxRate) []any {
		return []any{r.Pair, r.RateDay.Format(time.DateOnly), r.Rate, string(r.Source), r.ReceivedAt, quotedAt(r)}
	}, "insert fx rates")
}

var _ bar.PriceBarUpserter = (*Store)(nil)

// UpsertPriceBars writes the rows in one transaction, one statement per row, by the key (instrument, basis, session
// day): a differing row replaces the stored one, an equal one touches nothing, and no old value is kept. AdjustEpoch
// is ignored. Written is the rows inserted or replaced, Unchanged the rows given minus those. An empty input makes no
// database call.
func (s *Store) UpsertPriceBars(ctx context.Context, rows []contracts.PriceBar, writtenBy string) (bar.BarWriteCount, error) {
	order, err := s.order("price_bar")
	if err != nil {
		return bar.BarWriteCount{}, err
	}
	return s.writePriceBars(ctx, upsertPriceBarSQL, rows, writtenBy, "upsert price bars", order)
}

var _ bar.PriceBarReplacer = (*Store)(nil)

// ReplacePriceBars is UpsertPriceBars without the source rule: a differing row replaces the stored row of the same
// key whatever the source of either, an equal row counts as unchanged, and no row is deleted.
func (s *Store) ReplacePriceBars(ctx context.Context, rows []contracts.PriceBar, writtenBy string) (bar.BarWriteCount, error) {
	return s.writePriceBars(ctx, replacePriceBarSQL, rows, writtenBy, "replace price bars", nil)
}

func (s *Store) writePriceBars(ctx context.Context, sql string, rows []contracts.PriceBar, writtenBy, what string, order []string) (bar.BarWriteCount, error) {
	n, err := insertAll(ctx, s.db, sql, rows, func(r contracts.PriceBar) []any {
		args := []any{int64(r.InstrumentID), r.SessionDay.Format(time.DateOnly), string(r.Basis), r.Open, r.High, r.Low,
			r.Close, r.Volume, r.Currency, string(r.Source), r.ReceivedAt, writtenBy}
		if order != nil {
			args = append(args, order)
		}
		return args
	}, what)
	if err != nil {
		return bar.BarWriteCount{}, err
	}
	return bar.BarWriteCount{Written: n, Unchanged: len(rows) - n}, nil
}

var _ bar.FxRateUpserter = (*Store)(nil)

// UpsertFxRates writes the rows in one transaction, one statement per row: a differing value replaces the stored one,
// an equal one touches nothing, and no old value is kept. Written is the rows inserted or replaced, Unchanged the rows
// given minus those. An empty input makes no database call.
func (s *Store) UpsertFxRates(ctx context.Context, rows []contracts.FxRate, writtenBy string) (bar.FxWriteCount, error) {
	order, err := s.order("fx_rate")
	if err != nil {
		return bar.FxWriteCount{}, err
	}
	return s.writeFx(ctx, upsertFxRateSQL, rows, writtenBy, "upsert fx rates", order)
}

var _ bar.FxRateIntradayUpserter = (*Store)(nil)

// UpsertFxRatesIntraday writes the rows as UpsertFxRates does, except that a stored row is replaced only when its
// last writer was an intraday run (written_by starts with "fx_intraday:"); the newest mid and its quote instant
// replace the old ones even when the rate is equal.
func (s *Store) UpsertFxRatesIntraday(ctx context.Context, rows []contracts.FxRate, writtenBy string) (bar.FxWriteCount, error) {
	return s.writeFx(ctx, upsertFxIntradaySQL, rows, writtenBy, "upsert intraday fx rates", nil)
}

func (s *Store) writeFx(ctx context.Context, sql string, rows []contracts.FxRate, writtenBy, what string, order []string) (bar.FxWriteCount, error) {
	n, err := insertAll(ctx, s.db, sql, rows, func(r contracts.FxRate) []any {
		args := []any{r.Pair, r.RateDay.Format(time.DateOnly), r.Rate, string(r.Source), r.ReceivedAt, quotedAt(r), writtenBy}
		if order != nil {
			args = append(args, order)
		}
		return args
	}, what)
	if err != nil {
		return bar.FxWriteCount{}, err
	}
	return bar.FxWriteCount{Written: n, Unchanged: len(rows) - n}, nil
}

// quotedAt is the quote instant of r; a row that carries none was quoted when it was received.
func quotedAt(r contracts.FxRate) time.Time {
	if r.QuotedAt.IsZero() {
		return r.ReceivedAt
	}
	return r.QuotedAt
}

// wrap keeps a typed error as it is, makes a constraint violation (SQLSTATE class 23) Permanent, because the
// database repeats it on every attempt, and makes every other database error Retryable.
func wrap(err error, what string) error {
	if _, ok := errors.AsType[contracts.TypedError](err); ok {
		return err
	}
	if isConstraintViolation(err) {
		return permanent(fmt.Errorf("barpg: %s: %w", what, err))
	}
	return retryable(fmt.Errorf("barpg: %s: %w", what, err))
}

// isConstraintViolation reports whether err is a PostgreSQL integrity constraint violation (SQLSTATE class 23).
func isConstraintViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && strings.HasPrefix(pe.Code, "23")
}

// typedErr is a contracts.TypedError wrapping a cause.
type typedErr struct {
	kind  contracts.ErrorKind
	cause error
}

func (e *typedErr) Error() string             { return e.cause.Error() }
func (e *typedErr) Unwrap() error             { return e.cause }
func (e *typedErr) Kind() contracts.ErrorKind { return e.kind }

func retryable(err error) error { return &typedErr{kind: contracts.Retryable, cause: err} }
func permanent(err error) error { return &typedErr{kind: contracts.Permanent, cause: err} }

// pgDB is the pgx adapter of database.
type pgDB struct{ pool *pgxpool.Pool }

type pgTx struct{ tx pgx.Tx }

func (t pgTx) Exec(ctx context.Context, sql string, args ...any) (int64, error) {
	tag, err := t.tx.Exec(ctx, sql, args...)
	return tag.RowsAffected(), err
}

func (d pgDB) InTx(ctx context.Context, fn func(execer) error) error {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return err
	}
	if err := fn(pgTx{tx: tx}); err != nil {
		if rerr := tx.Rollback(context.WithoutCancel(ctx)); rerr != nil && !errors.Is(rerr, pgx.ErrTxClosed) {
			err = errors.Join(err, rerr)
		}
		return err
	}
	return tx.Commit(ctx)
}

func (d pgDB) Select(ctx context.Context, sql string, args []any, scan func(scanner) error) error {
	rows, err := d.pool.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (d pgDB) Close() error {
	d.pool.Close()
	return nil
}
