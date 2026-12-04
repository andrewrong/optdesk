package observationpg

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// tableSource is the source name of a row proved by the table a job writes.
const tableSource completeness.Source = "table"

// tableSQL answers, for a dataset that a job writes to a table of its own, which (subject, day) keys hold a usable row
// there. Arguments: first day, last day. Each row is the subject the contract names and the day (text). Such a dataset
// is never written to ops.observation_raw, so rd.observation_view_r1 holds nothing of it; a day with a usable row in the
// table is present whatever the run ledger says.
//
//   - obs.price_bar: rd.price_bar_r1 holds the rows with status ok; the subject is the name of the instrument, as a
//     bare key, as "<type>:<name>" (index:SPX, stock:X) and as "sym:<name>", the forms the contracts of bars_refresh use.
//   - obs.fx_rate: rd.fx_rate_r1 (status ok), subject the pair (USDJPY).
//   - account.capture and account.value: the rows of the household, subject "daily" and the alias.
var tableSQL = map[string]string{
	"obs.price_bar": `SELECT s, p.session_day::text FROM rd.price_bar_r1 p ` +
		`JOIN master.instrument i ON i.instrument_id = p.instrument_id ` +
		`CROSS JOIN LATERAL unnest(ARRAY[i.name, i.instrument_type || ':' || i.name, 'sym:' || i.name]) AS s ` +
		`WHERE p.basis = 'trades' AND p.session_day BETWEEN $1::date AND $2::date`,
	"obs.fx_rate": `SELECT pair, rate_day::text FROM rd.fx_rate_r1 WHERE rate_day BETWEEN $1::date AND $2::date`,
	"account.capture": `SELECT s, c.session_day::text FROM rd.account_capture_r1 c ` +
		`CROSS JOIN LATERAL unnest(ARRAY['daily', c.alias]) AS s ` +
		`WHERE c.status = 'ok' AND c.session_day BETWEEN $1::date AND $2::date`,
	"account.value": `SELECT s, v.session_day::text FROM rd.account_value_r1 v ` +
		`CROSS JOIN LATERAL unnest(ARRAY['daily', v.alias]) AS s ` +
		`WHERE v.session_day BETWEEN $1::date AND $2::date`,
}

// viewTable reads the keys of a table dataset as ok rows; subject "" is every subject.
func (s *Store) viewTable(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	rows := func(ctx context.Context, sql, from, to string) ([][2]string, error) {
		var out [][2]string
		err := s.db.Select(ctx, sql, []any{from, to}, func(sc scanner) error {
			var r [2]string
			if err := sc.Scan(&r[0], &r[1]); err != nil {
				return err
			}
			out = append(out, r)
			return nil
		})
		return out, err
	}
	return ViewFromTables(ctx, rows, dataset, subject, from, to)
}

// TableRows runs the SQL of a table dataset for the days from to to and returns its (subject, day) rows.
type TableRows func(ctx context.Context, sql string, from, to string) ([][2]string, error)

// ViewFromTables reads the keys of a table dataset through rows, as Store.View does over its database; the SQL is
// the one of tableSQL, so a fake below rows exercises the real statement.
func ViewFromTables(ctx context.Context, rows TableRows, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	sql, ok := tableSQL[dataset]
	if !ok {
		return nil, fmt.Errorf("observationpg: %s has no table", dataset)
	}
	got, err := rows(ctx, sql, string(from), string(to))
	if err != nil {
		return nil, fmt.Errorf("observationpg: read table of %s: %w", dataset, err)
	}
	out := []completeness.Stored{}
	seen := map[completeness.Key]bool{}
	for _, r := range got {
		k := completeness.Key{Dataset: dataset, Subject: r[0], Day: completeness.ObservationDay(r[1])}
		if (subject != "" && r[0] != subject) || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, completeness.Stored{Key: k, Source: tableSource, Status: completeness.StatusOK, Value: "present"})
	}
	return out, nil
}
