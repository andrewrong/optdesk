// Package thirteenfpg is the Postgres implementation of thirteenf over pgx. The Store is for the DSN line of the role
// ot_w_fundamental: it inserts into and reads masters.filing, masters.filing_manager and masters.holding. The
// ViewReader is for the role ot_ro_pages: it reads the two rd.master_*_r1 views.
package thirteenfpg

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
	"github.com/andrewrong/optdesk/internal/store/thirteenf"
)

// filingColumns are the columns of masters.filing, in the order of the argument list of a row and of a scan.
const filingColumns = `cik, accession, form, period, filing_date, accepted_at, is_amendment, amendment_no, ` +
	`amendment_type, report_type, manager_name, table_entry_total, table_value_total, fetched_at`

const managerColumns = `seq, name, manager_cik, file_number`

const holdingColumns = `issuer, class, cusip, value_usd, amount, amount_type, put_call, discretion, ` +
	`other_managers, voting_sole, voting_shared, voting_none`

// The inserts are insert-only. A filing whose key exists affects no row, and then nothing else is written.
const (
	insertFiling = `INSERT INTO masters.filing (` + filingColumns + `) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, ` +
		`$9, $10, $11, $12, $13, $14) ON CONFLICT (cik, accession) DO NOTHING`
	insertManager = `INSERT INTO masters.filing_manager (cik, accession, ` + managerColumns + `) VALUES ($1, $2, ` +
		`$3, $4, $5, $6)`
	insertHolding = `INSERT INTO masters.holding (cik, accession, row_no, ` + holdingColumns + `) VALUES ($1, $2, ` +
		`$3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`
)

// The reads name one CIK; filings are ordered by period, then acceptance instant (an unknown one last).
const (
	selectFilings = `SELECT ` + filingColumns + ` FROM masters.filing WHERE cik = $1 AND period >= $2 ` +
		`ORDER BY period, accepted_at, accession`
	selectFiling   = `SELECT ` + filingColumns + ` FROM masters.filing WHERE cik = $1 AND accession = $2`
	selectManagers = `SELECT ` + managerColumns + ` FROM masters.filing_manager WHERE cik = $1 AND accession = $2 ` +
		`ORDER BY seq`
	selectHoldings = `SELECT ` + holdingColumns + ` FROM masters.holding WHERE cik = $1 AND accession = $2 ` +
		`ORDER BY row_no`
)

// scanner reads the columns of the current row.
type scanner interface {
	Scan(dest ...any) error
}

// execer runs one statement inside a transaction and returns the rows it affected.
type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (int64, error)
}

// database is the seam under the store: the one place pgx is touched, replaced by a fake in unit tests.
type database interface {
	// InTx runs fn in one transaction: committed when fn returns nil, rolled back otherwise.
	InTx(ctx context.Context, fn func(execer) error) error
	// Select runs a query and calls scan once per row, in the order the database returns them.
	Select(ctx context.Context, sql string, args []any, scan func(scanner) error) error
	Close() error
}

type filingStore struct{ db database }

var _ thirteenf.Store = (*filingStore)(nil)

// SaveFiling writes the cover, the managers and the holdings in one transaction, all or nothing. A constraint
// violation (SQLSTATE class 23) is Permanent, any other database error Retryable.
func (s *filingStore) SaveFiling(ctx context.Context, doc thirteenf.Document) (bool, error) {
	cover, err := filingArgs(doc.Filing)
	if err != nil {
		return false, err
	}
	cik := normalCIK(doc.Filing.CIK)
	saved := false
	err = s.db.InTx(ctx, func(tx execer) error {
		n, err := tx.Exec(ctx, insertFiling, cover...)
		if err != nil || n == 0 {
			return err
		}
		saved = true
		return insertChildren(ctx, tx, cik, doc.Filing.Accession, doc)
	})
	if err != nil {
		return false, classify(fmt.Errorf("thirteenfpg: save %s: %w", doc.Filing.Accession, err))
	}
	return saved, nil
}

func insertChildren(ctx context.Context, tx execer, cik, accession string, doc thirteenf.Document) error {
	for _, m := range doc.Managers {
		if _, err := tx.Exec(ctx, insertManager, cik, accession, m.Seq, m.Name, m.CIK, m.FileNumber); err != nil {
			return fmt.Errorf("manager %d: %w", m.Seq, err)
		}
	}
	for i, h := range doc.Holdings {
		others := h.OtherManagers
		if others == nil {
			others = []int{} // a nil slice would be written as NULL
		}
		if _, err := tx.Exec(ctx, insertHolding, cik, accession, i+1, h.Issuer, h.Class, h.CUSIP, h.ValueUSD, h.Amount,
			h.AmountType, h.PutCall, h.Discretion, others, h.VotingSole, h.VotingShared, h.VotingNone); err != nil {
			return fmt.Errorf("holding row %d: %w", i+1, err)
		}
	}
	return nil
}

// filingArgs is the argument list of the cover row. A missing CIK, accession, period or filing day is Permanent.
func filingArgs(f thirteenf.Filing) ([]any, error) {
	cik := normalCIK(f.CIK)
	if cik == "" || f.Accession == "" {
		return nil, permanent(errors.New("thirteenfpg: empty cik or accession"))
	}
	period, err := time.Parse(time.DateOnly, string(f.Period))
	if err != nil {
		return nil, permanent(fmt.Errorf("thirteenfpg: period: %w", err))
	}
	filed, err := time.Parse(time.DateOnly, string(f.FilingDate))
	if err != nil {
		return nil, permanent(fmt.Errorf("thirteenfpg: filing date: %w", err))
	}
	var accepted *time.Time
	if !f.AcceptedAt.IsZero() {
		accepted = &f.AcceptedAt
	}
	return []any{cik, f.Accession, f.Form, period, filed, accepted, f.IsAmendment, f.AmendmentNo, f.AmendmentType,
		f.ReportType, f.ManagerName, f.TableEntryTotal, f.TableValueTotal, f.FetchedAt}, nil
}

// Filings returns the covers of one CIK with a period on or after from. None gives an empty slice; an empty CIK or
// a bad day is Permanent, a database error Retryable.
func (s *filingStore) Filings(ctx context.Context, cik string, from contracts.Day) ([]thirteenf.Filing, error) {
	day, err := time.Parse(time.DateOnly, string(from))
	if err != nil {
		return nil, permanent(fmt.Errorf("thirteenfpg: from day: %w", err))
	}
	if normalCIK(cik) == "" {
		return nil, permanent(errors.New("thirteenfpg: empty cik"))
	}
	out := []thirteenf.Filing{}
	err = s.db.Select(ctx, selectFilings, []any{normalCIK(cik), day}, func(sc scanner) error {
		f, err := scanFiling(sc)
		out = append(out, f)
		return err
	})
	if err != nil {
		return nil, retryable(fmt.Errorf("thirteenfpg: filings of %s: %w", cik, err))
	}
	return out, nil
}

// Filing returns one whole filing, false when it is not saved. A filing is written in one transaction and never
// changes, so the three reads need none.
func (s *filingStore) Filing(ctx context.Context, cik, accession string) (thirteenf.Document, bool, error) {
	var doc thirteenf.Document
	if normalCIK(cik) == "" || accession == "" {
		return doc, false, permanent(errors.New("thirteenfpg: empty cik or accession"))
	}
	found, err := s.read(ctx, []any{normalCIK(cik), accession}, &doc)
	if err != nil {
		return thirteenf.Document{}, false, retryable(fmt.Errorf("thirteenfpg: filing %s: %w", accession, err))
	}
	return doc, found, nil
}

func (s *filingStore) read(ctx context.Context, key []any, doc *thirteenf.Document) (bool, error) {
	found := false
	err := s.db.Select(ctx, selectFiling, key, func(sc scanner) error {
		f, err := scanFiling(sc)
		doc.Filing, found = f, true
		return err
	})
	if err != nil || !found {
		return false, err
	}
	err = s.db.Select(ctx, selectManagers, key, func(sc scanner) error {
		var m thirteenf.Manager
		err := sc.Scan(&m.Seq, &m.Name, &m.CIK, &m.FileNumber)
		doc.Managers = append(doc.Managers, m)
		return err
	})
	if err != nil {
		return false, err
	}
	err = s.db.Select(ctx, selectHoldings, key, func(sc scanner) error {
		h, err := scanHolding(sc)
		doc.Holdings = append(doc.Holdings, h)
		return err
	})
	return err == nil, err
}

// scanHolding reads the holding columns, after those of lead.
func scanHolding(sc scanner, lead ...any) (thirteenf.Holding, error) {
	var h thirteenf.Holding
	err := sc.Scan(append(lead, &h.Issuer, &h.Class, &h.CUSIP, &h.ValueUSD, &h.Amount, &h.AmountType, &h.PutCall,
		&h.Discretion, &h.OtherManagers, &h.VotingSole, &h.VotingShared, &h.VotingNone)...)
	if len(h.OtherManagers) == 0 {
		h.OtherManagers = nil
	}
	return h, err
}

// scanFiling reads the filing columns, and those of tail after them.
func scanFiling(sc scanner, tail ...any) (thirteenf.Filing, error) {
	var f thirteenf.Filing
	var period, filed time.Time
	var accepted *time.Time
	err := sc.Scan(append([]any{&f.CIK, &f.Accession, &f.Form, &period, &filed, &accepted, &f.IsAmendment,
		&f.AmendmentNo, &f.AmendmentType, &f.ReportType, &f.ManagerName, &f.TableEntryTotal, &f.TableValueTotal,
		&f.FetchedAt}, tail...)...)
	if err != nil {
		return f, err
	}
	f.Period = contracts.Day(period.Format(time.DateOnly))
	f.FilingDate = contracts.Day(filed.Format(time.DateOnly))
	if accepted != nil {
		f.AcceptedAt = accepted.UTC()
	}
	f.FetchedAt = f.FetchedAt.UTC()
	return f, nil
}

// normalCIK is the CIK without its leading zeros, the form the tables hold.
func normalCIK(cik string) string { return strings.TrimLeft(cik, "0") }

// Close releases the connections.
func (s *filingStore) Close() error { return s.db.Close() }

// Open connects to the database named by dsn (the line of the role ot_w_fundamental, passed in by the caller). It
// applies no migration.
func Open(ctx context.Context, dsn string) (thirteenf.Store, error) {
	pool, err := connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &filingStore{db: pgDB{pool: pool}}, nil
}

// connect opens a pool and checks that the database answers.
func connect(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, permanent(fmt.Errorf("thirteenfpg: open: %w", err))
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, retryable(fmt.Errorf("thirteenfpg: ping: %w", err))
	}
	return pool, nil
}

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

// classify types a database error: a constraint violation (SQLSTATE class 23) is Permanent, else Retryable.
func classify(err error) error {
	var pe *pgconn.PgError
	if errors.As(err, &pe) && strings.HasPrefix(pe.Code, "23") {
		return permanent(err)
	}
	return retryable(err)
}
