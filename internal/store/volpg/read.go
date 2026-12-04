package volpg

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/vol"
)

// The reader reads the views of the schema rd and never a base table.
const (
	// metricSQL argument: the FRED series id.
	metricSQL = `SELECT metric FROM rd.vol_priority_r1 WHERE source = 'fred' AND source_key = $1`
	// orderSQL argument: the metric.
	orderSQL = `SELECT source FROM rd.vol_priority_r1 WHERE metric = $1 ORDER BY priority`
	// daysSQL arguments: the metric, the first day, the last day.
	daysSQL = `SELECT source, to_char(day, 'YYYY-MM-DD'), value::float8 FROM rd.vol_source_day_r1 ` +
		`WHERE metric = $1 AND day BETWEEN $2::date AND $3::date`
)

// Reader is the vol.Reader over PostgreSQL.
type Reader struct{ pool *pgxpool.Pool }

var _ vol.Reader = (*Reader)(nil)

// Open connects to the database named by dsn (the line of the role ot_runner or ot_ro_pages). It applies no
// migration.
func Open(ctx context.Context, dsn string) (*Reader, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("volpg: open: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("volpg: ping: %w", err)
	}
	return &Reader{pool: pool}, nil
}

// Close releases the connections.
func (r *Reader) Close() error {
	r.pool.Close()
	return nil
}

// VolPoints returns the points of the metric whose FRED series id is fredID with day between from and to,
// ascending by day, each from the source Pick chooses. The priority table is read at every call.
func (r *Reader) VolPoints(ctx context.Context, fredID string, from, to contracts.Day) ([]vol.Point, error) {
	var metric string
	if err := r.pool.QueryRow(ctx, metricSQL, fredID).Scan(&metric); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("volpg: series %s: %w", fredID, vol.ErrUnknownSeries)
		}
		return nil, fmt.Errorf("volpg: metric of %s: %w", fredID, err)
	}
	order, err := r.order(ctx, metric)
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, daysSQL, metric, string(from), string(to))
	if err != nil {
		return nil, fmt.Errorf("volpg: %s days: %w", metric, err)
	}
	defer rows.Close()
	by := map[vol.Source]map[contracts.Day]float64{}
	for rows.Next() {
		var src, day string
		var v float64
		if err := rows.Scan(&src, &day, &v); err != nil {
			return nil, fmt.Errorf("volpg: %s days: %w", metric, err)
		}
		s := vol.Source(src)
		if by[s] == nil {
			by[s] = map[contracts.Day]float64{}
		}
		by[s][contracts.Day(day)] = v
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("volpg: %s days: %w", metric, err)
	}
	return Pick(order, by), nil
}

func (r *Reader) order(ctx context.Context, metric string) ([]vol.Source, error) {
	rows, err := r.pool.Query(ctx, orderSQL, metric)
	if err != nil {
		return nil, fmt.Errorf("volpg: %s priority: %w", metric, err)
	}
	defer rows.Close()
	var order []vol.Source
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("volpg: %s priority: %w", metric, err)
		}
		order = append(order, vol.Source(s))
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("volpg: %s priority: %w", metric, err)
	}
	return order, nil
}
