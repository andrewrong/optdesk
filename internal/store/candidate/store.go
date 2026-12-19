package candidate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// columns are the columns of the table and of the view r1, in the order of the argument list of a row and of the
// scan of a row.
const columns = `session_day, run_id, kind, instrument_id, alias, rule_version, issuer, underlying_id, expiry, dte, ` +
	`option_right, strike, multiplier, bid_eod, ask, spot, buy_price, sale_price, break_even, annualized_yield, ` +
	`delta, iv, status, gates, marks, fits, next_earnings, earnings_state, next_ex_date, ex_amount, extrinsic, ` +
	`rank, rank_in_underlying, computed_at, settings_version`

const columnCount = 35

// insertSQL is an insert-only INSERT: a row whose primary key exists is skipped, never replaced, so writing the same
// rows twice stores nothing new.
var insertSQL = "INSERT INTO candidates.option_candidate (" + columns + ") VALUES (" + placeholders(columnCount) +
	") ON CONFLICT DO NOTHING"

func placeholders(n int) string {
	var s strings.Builder
	for i := 1; i <= n; i++ {
		if i > 1 {
			s.WriteString(", ")
		}
		fmt.Fprintf(&s, "$%d", i)
	}
	return s.String()
}

// scanner reads the columns of the current row.
type scanner interface {
	Scan(dest ...any) error
}

// database is the seam under the store: the one place pgx is touched, replaced by a fake in unit tests.
type database interface {
	// InsertAll runs one statement once per argument list, all in one transaction, and returns the number of rows
	// the database inserted (a row the statement skipped counts 0).
	InsertAll(ctx context.Context, sql string, rows [][]any) (int, error)
	// Select runs a query and calls scan once per row, in the order the database returns them.
	Select(ctx context.Context, sql string, args []any, scan func(scanner) error) error
	Close() error
}

// Store is the candidate store: a store.CandidateWriter and a store.CandidateReader.
type Store struct {
	db  database
	log *slog.Logger // nil logs to slog.Default
}

func (s *Store) logger() *slog.Logger {
	if s.log == nil {
		return slog.Default()
	}
	return s.log
}

// Open connects to the database named by dsn (the line store.DSNEnvCandidate, passed in by the caller) and
// returns the store. It applies no migration: the schema is made by goose with the role ot_owner.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, permanent(fmt.Errorf("candidate: open: %w", err))
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, retryable(fmt.Errorf("candidate: ping: %w", err))
	}
	return &Store{db: pgDB{pool: pool}}, nil
}

// claimingDB is a database that can claim a run slot and insert the rows in one transaction.
type claimingDB interface {
	// InsertClaimed runs claimSQL with claim; when it inserts no row (the slot is taken) nothing else is written
	// and the result is 0, nil. Otherwise it runs as InsertAll in the same transaction.
	InsertClaimed(ctx context.Context, claimSQL string, claim []any, sql string, rows [][]any) (int, error)
}

const claimSQL = `INSERT INTO candidates.run_slot (session_day, slot, run_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`

// insertAll writes the rows; with a slot it first claims (session day, slot) in the same transaction.
func (s *Store) insertAll(ctx context.Context, sql string, args [][]any, slot string) (int, error) {
	if slot == "" {
		return s.db.InsertAll(ctx, sql, args)
	}
	cd, ok := s.db.(claimingDB)
	if !ok {
		return 0, errors.New("the database cannot claim a run slot")
	}
	return cd.InsertClaimed(ctx, claimSQL, []any{args[0][0], slot, args[0][1]}, sql, args)
}

// Close releases the connections.
func (s *Store) Close() error { return s.db.Close() }

// InsertCandidates inserts the rows in one transaction; none of them is replaced. A row whose key exists is skipped
// and not counted, the other rows of the call are still written, and the result is the number of rows really
// inserted. No rows inserts none and makes no database call. A row with no session day, run id or kind, or with an
// unknown kind, fails the call before anything is written. A not-null, foreign-key or check violation (SQLSTATE
// class 23 other than a duplicate key, which is skipped) is a Permanent error, since the same rows fail again;
// every other database error is Retryable.
func (s *Store) InsertCandidates(ctx context.Context, rows []store.Candidate) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	args := make([][]any, 0, len(rows))
	for i, c := range rows {
		a, err := rowArgs(c)
		if err != nil {
			return 0, fmt.Errorf("candidate: row %d: %w", i, err)
		}
		args = append(args, a)
	}
	n, err := s.db.InsertAll(ctx, insertSQL, args)
	if err != nil {
		err = fmt.Errorf("candidate: insert: %w", err)
		if isConstraintViolation(err) {
			return 0, permanent(err)
		}
		return 0, retryable(err)
	}
	return n, nil
}

func rowArgs(c store.Candidate) ([]any, error) {
	day, err := parseDay(c.SessionDay)
	if err != nil {
		return nil, err
	}
	if c.RunID == "" {
		return nil, permanent(fmt.Errorf("empty run id"))
	}
	if !validKind(c.Kind) {
		return nil, permanent(fmt.Errorf("unknown kind %q", c.Kind))
	}
	expiry, err := parseDay(c.Expiry)
	if err != nil {
		return nil, err
	}
	next, err := parseOptDay(c.NextEarnings)
	if err != nil {
		return nil, err
	}
	ex, err := parseOptDay(c.NextExDate)
	if err != nil {
		return nil, err
	}
	return []any{day, c.RunID, c.Kind, c.InstrumentID, c.Alias, c.RuleVersion, c.Issuer, c.UnderlyingID, expiry, c.DTE,
		c.Right, c.Strike, c.Multiplier, c.BidEod, c.Ask, c.Spot, c.BuyPrice, c.SalePrice, c.BreakEven,
		c.AnnualizedYield, c.Delta, c.Iv, c.Status, c.Gates, c.Marks, c.Fits, next, c.EarningsState, ex,
		c.ExAmount, c.Extrinsic, c.Rank, c.RankInUnderlying, c.ComputedAt, c.SettingsVersion}, nil
}

func validKind(k string) bool {
	return k == "short_put" || k == "covered_call" || k == "held_call_guard"
}

// parseDay turns a contracts.Day into the date it names.
func parseDay(d contracts.Day) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return time.Time{}, permanent(fmt.Errorf("candidate: bad day %q: %w", d, err))
	}
	return t, nil
}

func parseOptDay(d *contracts.Day) (*time.Time, error) {
	if d == nil {
		return nil, nil
	}
	t, err := parseDay(*d)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// typedErr is a contracts.TypedError wrapping a cause.
type typedErr struct {
	kind  contracts.ErrorKind
	cause error
}

func (e *typedErr) Error() string             { return e.cause.Error() }
func (e *typedErr) Unwrap() error             { return e.cause }
func (e *typedErr) Kind() contracts.ErrorKind { return e.kind }

// isConstraintViolation reports whether err holds a PostgreSQL error of SQLSTATE class 23.
func isConstraintViolation(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && strings.HasPrefix(pe.Code, "23")
}

func retryable(err error) error { return &typedErr{kind: contracts.Retryable, cause: err} }
func permanent(err error) error { return &typedErr{kind: contracts.Permanent, cause: err} }

// pgDB is the pgx adapter of database.
type pgDB struct{ pool *pgxpool.Pool }

func (d pgDB) InsertAll(ctx context.Context, sql string, rows [][]any) (int, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var b pgx.Batch
	for _, r := range rows {
		b.Queue(sql, r...)
	}
	res := tx.SendBatch(ctx, &b)
	inserted := 0
	for range rows {
		tag, err := res.Exec()
		if err != nil {
			_ = res.Close()
			return 0, err
		}
		inserted += int(tag.RowsAffected())
	}
	if err := res.Close(); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return inserted, nil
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

func (d pgDB) InsertClaimed(ctx context.Context, claimSQL string, claim []any, sql string, rows [][]any) (int, error) {
	tx, err := d.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, claimSQL, claim...)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, nil
	}
	inserted := 0
	for _, r := range rows {
		t, err := tx.Exec(ctx, sql, r...)
		if err != nil {
			return 0, err
		}
		inserted += int(t.RowsAffected())
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return inserted, nil
}
