// Package presence is the one place that decides whether a dataset has a usable row for a key and a day, and which
// source supplied it. It reads the tables the jobs write (through their rd views) and nothing else: the run ledger
// (ops.capture_run, ops.capture_present), the observation raw table and the job gap records say what was attempted
// and why it failed, never what is present. A key with a usable row is present even when the run that wrote it
// failed; a run marked done without a usable row leaves the key missing.
//
// Each dataset is registered once below with its table statement and its usable-row rule. Catch-up, the weekly scan,
// job_gap, the reconcile markers and the data health page reach it through observationpg.Store.View, which is given
// a Reader; no other
// package queries these tables to answer present or missing.
package presence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Row is one usable row of a real table: the subject the contract names, the day, the source that supplied it and the
// value the contract's Valid rule reads ("present" for a dataset whose row has no single value).
type Row struct {
	Subject string
	Day     completeness.ObservationDay
	Source  string
	Value   string
}

// Rows runs a registered statement for the days from to to (YYYY-MM-DD) and returns its rows. The statement of a
// dataset takes two arguments, the first and the last day, and selects subject, day (text), source and value.
type Rows func(ctx context.Context, sql, from, to string) ([]Row, error)

// Result answers a lookup: whether the key has a usable row and the source of the row that provides it.
type Result struct {
	Present bool
	Source  string
}

// SeriesNoValue is the dataset of the days a series is stored without a value: the source answered and has none. It is
// no usable row of obs.series_point; only the work ledger reads it, to count the day as answered.
const SeriesNoValue = "obs.series_point.no_value"

// IvIbkrNoValue is the dataset of the days a name is stored without an implied volatility although the source answered:
// missing with reason bad_input (a refused or placeholder close). Only the work ledger reads it, to count the day as answered.
const IvIbkrNoValue = "readings.iv_ibkr.no_value"

// PriceBarCloses is the dataset of the daily bars with their close as the value. It is obs.price_bar for the work
// ledger, which has to tell a restated close from the same one; no contract reads it.
const PriceBarCloses = "obs.price_bar.close"

// accountSource is the source of the household rows, which carry no source column of their own.
const accountSource = "account"

// tableSQL registers, for a dataset, the statement that selects its usable rows. Rows of one key from several sources
// are returned ordered by source, so the first of them is the one a lookup reports.
//
//   - obs.price_bar: rd.price_bar_r1 holds the rows with status ok; the subject is the name of the instrument, as a
//     bare key, as "<type>:<name>" (index:SPX, stock:X) and as "sym:<name>", the forms the contracts of bars_refresh use.
//   - PriceBarCloses: the rows of the same view, the value the close.
//   - obs.fx_rate: rd.fx_rate_r1 (status ok), subject the pair (USDJPY).
//   - account.capture and account.value: the rows of the household, subject "daily" and the alias.
//   - obs.series_point: rd.series_point_r1 without void rows; a usable row has status present and a value, the
//     subject is the series id.
//   - SeriesNoValue: the rows of the same view with status no_value.
//   - readings.iv_ibkr: the readings of market.iv_ibkr in rd.reading_r1; a usable row is ok with a value, the subject is
//     the subject key of iv_history (name|subject_kind|subject). It is not the ledger dataset readings.reading, which
//     holds every figure: the marks of that dataset stay as the ledger has them.
//   - IvIbkrNoValue: the rows of the same view in state missing_input with reason code 5 (bad_input).
var tableSQL = map[string]string{
	"obs.price_bar": `SELECT s, p.session_day::text, p.source, 'present' FROM rd.price_bar_r1 p ` +
		`JOIN master.instrument i ON i.instrument_id = p.instrument_id ` +
		`CROSS JOIN LATERAL unnest(ARRAY[i.name, i.instrument_type || ':' || i.name, 'sym:' || i.name]) AS s ` +
		`WHERE p.basis = 'trades' AND p.session_day BETWEEN $1::date AND $2::date ORDER BY s, p.session_day, p.source`,
	PriceBarCloses: `SELECT s, p.session_day::text, p.source, p.close::text FROM rd.price_bar_r1 p ` +
		`JOIN master.instrument i ON i.instrument_id = p.instrument_id ` +
		`CROSS JOIN LATERAL unnest(ARRAY[i.name, i.instrument_type || ':' || i.name, 'sym:' || i.name]) AS s ` +
		`WHERE p.basis = 'trades' AND p.session_day BETWEEN $1::date AND $2::date ORDER BY s, p.session_day, p.source`,
	"obs.fx_rate": `SELECT pair, rate_day::text, source, 'present' FROM rd.fx_rate_r1 ` +
		`WHERE rate_day BETWEEN $1::date AND $2::date ORDER BY pair, rate_day, source`,
	"account.capture": `SELECT s, c.session_day::text, '` + accountSource + `', 'present' FROM rd.account_capture_r1 c ` +
		`CROSS JOIN LATERAL unnest(ARRAY['daily', c.alias]) AS s ` +
		`WHERE c.status = 'ok' AND c.session_day BETWEEN $1::date AND $2::date ORDER BY s, c.session_day`,
	"account.value": `SELECT s, v.session_day::text, '` + accountSource + `', 'present' FROM rd.account_value_r1 v ` +
		`CROSS JOIN LATERAL unnest(ARRAY['daily', v.alias]) AS s ` +
		`WHERE v.session_day BETWEEN $1::date AND $2::date ORDER BY s, v.session_day`,
	"obs.series_point": `SELECT series_id, observation_date::text, source, value::text FROM rd.series_point_r1 ` +
		`WHERE status = 'present' AND value IS NOT NULL AND observation_date BETWEEN $1::date AND $2::date ` +
		`ORDER BY series_id, observation_date, source`,
	SeriesNoValue: `SELECT series_id, observation_date::text, source, 'no_value' FROM rd.series_point_r1 ` +
		`WHERE status = 'no_value' AND observation_date BETWEEN $1::date AND $2::date ` +
		`ORDER BY series_id, observation_date, source`,
	"readings.iv_ibkr": `SELECT name || '|' || subject_kind || '|' || subject, day::text, origin::text, value::text ` +
		`FROM rd.reading_r1 WHERE name = 'market.iv_ibkr' AND state = 'ok' AND value IS NOT NULL ` +
		`AND day BETWEEN $1::date AND $2::date ORDER BY 1, day`,
	IvIbkrNoValue: `SELECT name || '|' || subject_kind || '|' || subject, day::text, origin::text, 'no_value' ` +
		`FROM rd.reading_r1 WHERE name = 'market.iv_ibkr' AND state = 'missing_input' AND reason_code = 5 ` +
		`AND day BETWEEN $1::date AND $2::date ORDER BY 1, day`,
}

// Registered reports whether the dataset has a table and a usable-row rule here.
func Registered(dataset string) bool {
	_, ok := tableSQL[dataset]
	return ok
}

// Reader answers presence over a database reached through Rows.
type Reader struct {
	rows    Rows
	close   func()
	aliases []string
}

// StatementSubject is the subject of the statement_capture key of account.capture.
const StatementSubject = "flex"

// WithStatementAliases sets the statement aliases of the book (the alias set of statement_capture) and returns r.
// The statement key of account.capture is present on a day iff every one of them has a usable row that day.
func (r *Reader) WithStatementAliases(aliases []string) *Reader {
	r.aliases = append([]string(nil), aliases...)
	return r
}

// New returns a Reader that runs its statements through rows.
func New(rows Rows) *Reader { return &Reader{rows: rows} }

// Open connects to the database named by dsn and returns a Reader over it; it reads only the rd views of the
// registered tables and master.instrument. Close releases the connections.
func Open(ctx context.Context, dsn string) (*Reader, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("presence: open: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("presence: ping: %w", err)
	}
	return &Reader{rows: poolRows(pool), close: pool.Close}, nil
}

func poolRows(pool *pgxpool.Pool) Rows {
	return func(ctx context.Context, sql, from, to string) ([]Row, error) {
		rs, err := pool.Query(ctx, sql, from, to)
		if err != nil {
			return nil, err
		}
		defer rs.Close()
		var out []Row
		for rs.Next() {
			var r Row
			var day string
			if err := rs.Scan(&r.Subject, &day, &r.Source, &r.Value); err != nil {
				return nil, err
			}
			r.Day = completeness.ObservationDay(day)
			out = append(out, r)
		}
		return out, rs.Err()
	}
}

// Close releases what Open acquired; a Reader made by New has nothing to release.
func (r *Reader) Close() error {
	if r.close != nil {
		r.close()
	}
	return nil
}

// Registered reports whether the dataset has a table and a usable-row rule here.
func (r *Reader) Registered(dataset string) bool { return Registered(dataset) }

// Range returns the usable rows of dataset in [from, to], one per (subject, day): the one of the first source by name.
// An empty subject means every subject. The dataset must be registered.
func (r *Reader) Range(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]Row, error) {
	sql, ok := tableSQL[dataset]
	if !ok {
		return nil, fmt.Errorf("presence: %s has no table", dataset)
	}
	got, err := r.rows(ctx, sql, string(from), string(to))
	if err != nil {
		return nil, fmt.Errorf("presence: read table of %s: %w", dataset, err)
	}
	type key struct {
		subject string
		day     completeness.ObservationDay
	}
	seen := map[key]bool{}
	out := []Row{}
	for _, row := range got {
		k := key{row.Subject, row.Day}
		if (subject != "" && row.Subject != subject) || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, row)
	}
	if dataset == "account.capture" && (subject == "" || subject == StatementSubject) {
		out = append(out, r.statementRows(got)...)
	}
	return out, nil
}

// statementRows derives the rows of the statement key (subject StatementSubject) from the usable rows of
// account.capture: one per day on which every statement alias has a usable row.
func (r *Reader) statementRows(got []Row) []Row {
	if len(r.aliases) == 0 {
		return nil
	}
	have := map[completeness.ObservationDay]map[string]bool{}
	var days []completeness.ObservationDay
	for _, row := range got {
		if have[row.Day] == nil {
			have[row.Day] = map[string]bool{}
			days = append(days, row.Day)
		}
		have[row.Day][row.Subject] = true
	}
	var out []Row
	for _, day := range days {
		if r.hasEveryAlias(have[day]) {
			out = append(out, Row{Subject: StatementSubject, Day: day, Source: accountSource, Value: "present"})
		}
	}
	return out
}

func (r *Reader) hasEveryAlias(subjects map[string]bool) bool {
	for _, a := range r.aliases {
		if !subjects[a] {
			return false
		}
	}
	return true
}

// Lookup says whether dataset has a usable row for subject on day, and the source of that row.
func (r *Reader) Lookup(ctx context.Context, dataset, subject string, day completeness.ObservationDay) (Result, error) {
	rows, err := r.Range(ctx, dataset, subject, day, day)
	if err != nil {
		return Result{}, err
	}
	for _, row := range rows {
		if row.Subject == subject && row.Day == day {
			return Result{Present: true, Source: row.Source}, nil
		}
	}
	return Result{}, nil
}

// View returns the usable rows of Range as stored observations with status ok, for the completeness rules.
func (r *Reader) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	rows, err := r.Range(ctx, dataset, subject, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]completeness.Stored, 0, len(rows))
	for _, row := range rows {
		out = append(out, completeness.Stored{
			Key:    completeness.Key{Dataset: dataset, Subject: row.Subject, Day: row.Day},
			Source: completeness.Source(row.Source), Status: completeness.StatusOK, Value: row.Value,
		})
	}
	return out, nil
}
