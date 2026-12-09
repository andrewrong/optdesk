package barpg

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// selectSpotPriceSQL arguments: instrument_id. The view holds one row per instrument.
const selectSpotPriceSQL = `SELECT price, currency, event_ts, received_at FROM rd.spot_price_r1 WHERE instrument_id = $1`

// SpotPrice returns the cached latest price of an instrument (obs.spot_price); ok is false when it has no row.
func (s *Store) SpotPrice(ctx context.Context, instrumentID int64) (contracts.SpotPrice, bool, error) {
	var (
		out   contracts.SpotPrice
		found bool
	)
	err := s.db.Select(ctx, selectSpotPriceSQL, []any{instrumentID}, func(sc scanner) error {
		var ev *time.Time
		if err := sc.Scan(&out.Price, &out.Currency, &ev, &out.ReceivedAt); err != nil {
			return err
		}
		out.InstrumentID, out.EventTs, found = int(instrumentID), ev, true
		out.ReceivedAt = out.ReceivedAt.UTC()
		return nil
	})
	if err != nil {
		return contracts.SpotPrice{}, false, retryable(fmt.Errorf("barpg: spot price: %w", err))
	}
	return out, found, nil
}
