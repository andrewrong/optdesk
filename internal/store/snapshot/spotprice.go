package snapshot

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// upsertSpotPriceSQL writes the one row of an instrument, replacing the row it has. Arguments, in order:
// instrument_id, price, currency, event_ts, received_at, session_day.
const upsertSpotPriceSQL = `INSERT INTO obs.spot_price (instrument_id, price, currency, event_ts, received_at, ` +
	`session_day) VALUES ($1, $2, $3, $4, $5, $6) ` +
	`ON CONFLICT (instrument_id) DO UPDATE SET price = EXCLUDED.price, currency = EXCLUDED.currency, ` +
	`event_ts = EXCLUDED.event_ts, received_at = EXCLUDED.received_at, session_day = EXCLUDED.session_day`

// UpsertSpotPrices writes the rows in one transaction, one row per instrument_id; a row of an instrument that has
// none yet is added, else it replaces the old one. An instrument that is not in rows is not touched. An empty
// input makes no database call.
func (s *quoteSnapshotStore) UpsertSpotPrices(ctx context.Context, rows []contracts.SpotPrice) error {
	if len(rows) == 0 {
		return nil
	}
	err := s.db.InTx(ctx, func(tx execer) error {
		for _, r := range rows {
			if err := tx.Exec(ctx, upsertSpotPriceSQL, r.InstrumentID, r.Price, r.Currency, r.EventTs,
				r.ReceivedAt, r.SessionDay.Time); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return retryable(fmt.Errorf("spot_price: upsert: %w", err))
	}
	return nil
}
