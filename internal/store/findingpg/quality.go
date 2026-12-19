package findingpg

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// qualityTables are the quote datasets of the daily report: the dataset name, its view and the column that holds
// the stock price of the row, and whether the view has a slot column (option_eod has none: one close per day, so the
// identical-quotes count is skipped).
var qualityTables = []struct {
	dataset, view, price string
	slotted              bool
}{
	{"option_open", "rd.option_open_r1", "underlying_price", true},
	{"quote_snapshot", "rd.quote_snapshot_r1", "last", true},
	{"option_eod", "rd.option_eod_r1", "underlying_price", false},
}

// zoneOf is the local zone of the currency of a row; a currency with no zone gives NULL, so its rows never count as late.
const zoneOf = `CASE currency WHEN 'USD' THEN 'America/New_York' WHEN 'JPY' THEN 'Asia/Tokyo' END`

const (
	// qualityTotalsSQL %[1]s view, %[2]s price column: rows, rows without bid or ask, rows without a stock price,
	// instruments, rows received on a later local day than the session day and old quotes (event_ts more than $3
	// minutes before received_at; the view keeps event_ts of a row it masks).
	qualityTotalsSQL = `SELECT count(*)::int, (count(*) FILTER (WHERE bid IS NULL OR ask IS NULL))::int,
    (count(*) FILTER (WHERE %[2]s IS NULL))::int, count(DISTINCT instrument_id)::int,
    (count(*) FILTER (WHERE (received_at AT TIME ZONE ` + zoneOf + `)::date > session_day))::int,
    (count(*) FILTER (WHERE received_at - event_ts > make_interval(mins => $3::int)))::int
FROM %[1]s WHERE session_day = $1::date AND currency = $2`

	// qualityIdenticalSQL: instruments seen in two slots or more whose bid, ask and last never change across them.
	qualityIdenticalSQL = `SELECT count(*)::int FROM (SELECT instrument_id FROM %[1]s
WHERE session_day = $1::date AND currency = $2 AND bid IS NOT NULL
GROUP BY instrument_id HAVING count(DISTINCT slot) >= 2 AND count(DISTINCT (bid, ask, last)) = 1) s`

	// qualityBatchesSQL: per capture batch, the rows and those not of the expected market data type or quoted on an
	// earlier local day than the session day.
	qualityBatchesSQL = `SELECT capture_id::text, count(*)::int,
    (count(*) FILTER (WHERE market_data_type <> $3 OR (event_ts IS NOT NULL
        AND (event_ts AT TIME ZONE ` + zoneOf + `)::date < session_day)))::int
FROM %[1]s WHERE session_day = $1::date AND currency = $2 GROUP BY capture_id ORDER BY capture_id`
)

// QualityBatch is one capture batch: its rows and those that are not of the expected market data type or are
// quoted on an earlier local day than the session day.
type QualityBatch struct {
	Batch       string
	Rows, Stale int
}

// QualityRows is what the stored rows of one quote dataset, one day and one currency say.
type QualityRows struct {
	Dataset                           string
	Rows, BidAskMissing, PriceMissing int
	Instruments, IdenticalInstruments int
	Batches                           []QualityBatch
	LateRows, OldRows                 int
}

// QualityReader reads the quote quality of a day; cmd/ot adapts it to the data check.
type QualityReader struct{ pool *pgxpool.Pool }

// OpenQuality connects with the line of the data check role; the view of the quote snapshots needs the grants of
// migrations 0100 and 0110. It applies no migration.
func OpenQuality(ctx context.Context, dsn string) (*QualityReader, error) {
	pool, err := openPool(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &QualityReader{pool: pool}, nil
}

// Close closes the connection pool.
func (q *QualityReader) Close() error {
	q.pool.Close()
	return nil
}

// Quality reads the stored rows of the day of one currency; it never asks the broker.
func (q *QualityReader) Quality(ctx context.Context, day contracts.Day, currency string, expectedType, oldQuoteMinutes int) ([]QualityRows, error) {
	out := make([]QualityRows, 0, len(qualityTables))
	for _, t := range qualityTables {
		d := QualityRows{Dataset: t.dataset}
		err := q.pool.QueryRow(ctx, fmt.Sprintf(qualityTotalsSQL, t.view, t.price), string(day), currency, oldQuoteMinutes).
			Scan(&d.Rows, &d.BidAskMissing, &d.PriceMissing, &d.Instruments, &d.LateRows, &d.OldRows)
		if err != nil {
			return nil, fmt.Errorf("findingpg: quality %s: %w", t.dataset, err)
		}
		if t.slotted {
			err = q.pool.QueryRow(ctx, fmt.Sprintf(qualityIdenticalSQL, t.view), string(day), currency).Scan(&d.IdenticalInstruments)
			if err != nil {
				return nil, fmt.Errorf("findingpg: quality %s identical: %w", t.dataset, err)
			}
		}
		rows, err := q.pool.Query(ctx, fmt.Sprintf(qualityBatchesSQL, t.view), string(day), currency, expectedType)
		if err != nil {
			return nil, fmt.Errorf("findingpg: quality %s batches: %w", t.dataset, err)
		}
		for rows.Next() {
			var b QualityBatch
			if err := rows.Scan(&b.Batch, &b.Rows, &b.Stale); err != nil {
				rows.Close()
				return nil, fmt.Errorf("findingpg: quality %s batches: %w", t.dataset, err)
			}
			d.Batches = append(d.Batches, b)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("findingpg: quality %s batches: %w", t.dataset, err)
		}
		out = append(out, d)
	}
	return out, nil
}
