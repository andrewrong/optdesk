package barsrefresh

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

const basisAdjusted = "adjusted_last"

// adjusted is the weekly IB step of one key with no yfinance route (a routed key never reaches it): when the key has no adjusted_last winner row, or its newest
// winner row was received adjusted_cadence_days or more calendar days before the run day, it asks
// once for the whole backfill window up to now and upserts every answered row by key in one
// call, after the weekly con_id recheck of the key. A failure leaves the stored rows as they are. A cadence of 0 or less switches the step off.
func (r *runState) adjusted(ctx context.Context, key string, id int64, c broker.Contract) contracts.TypedError {
	cadence := r.j.m.AdjustedCadenceDays
	if cadence <= 0 {
		return nil
	}
	stored, err := r.j.r.PriceBars(ctx, id, basisAdjusted, firstDay, r.day)
	if err != nil {
		return asTyped(err, contracts.Retryable)
	}
	if len(stored) > 0 && r.dayTime.Sub(newestReceivedDay(stored)) < time.Duration(cadence)*24*time.Hour {
		return nil
	}
	t := r.j.byKey[key]
	if err := shared.RecheckConID(ctx, r.j.log, r.j.book, r.j.b, t.spec, t.contract); err != nil {
		r.j.log.Warn("con_id recheck failed", "key", key, "err", err) // the weekly pull goes on with the stored id
	}
	bars, err := r.history(ctx, broker.BarAdjustedLast, r.j.m.BackfillDays, "")
	if err != nil {
		return asTyped(err, contracts.Retryable)
	}
	rows, terr := r.rows(bars, true, id, c.Currency)
	if terr != nil {
		return terr
	}
	return r.upsert(ctx, rows)
}

// newestReceivedDay is the UTC calendar day of the latest ReceivedAt of rows.
func newestReceivedDay(rows []contracts.PriceBar) time.Time {
	var newest time.Time
	for _, r := range rows {
		if r.ReceivedAt.After(newest) {
			newest = r.ReceivedAt
		}
	}
	y, m, d := newest.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
