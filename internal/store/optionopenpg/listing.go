package optionopenpg

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/openquote"
)

var (
	_ openquote.OptionListingStore = (*store)(nil)
	_ openquote.OptionRetireStore  = (*store)(nil)
)

const (
	// putListingSQL arguments: session_day, underlying_id, expiry, class, right, conid, strike, multiplier,
	// deliverable, listed_at. The same answer written twice is one row.
	putListingSQL = `INSERT INTO master.option_listing (session_day, underlying_id, expiry, class, "right", conid, strike, ` +
		`multiplier, deliverable, listed_at) VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9, $10) ` +
		`ON CONFLICT (session_day, underlying_id, expiry, class, "right", conid) ` +
		`DO UPDATE SET strike = EXCLUDED.strike, multiplier = EXCLUDED.multiplier, deliverable = EXCLUDED.deliverable, ` +
		`listed_at = EXCLUDED.listed_at`

	// The contract is found by its identity; arguments: underlying_id, currency, exchange, trading_class,
	// multiplier, expiry, strike, right.
	retireSQL = `UPDATE master.option_contract SET retired_at = now() WHERE underlying_id = $1 AND currency = $2 ` +
		`AND exchange = $3 AND trading_class = $4 AND multiplier = $5::numeric AND expiry = $6 AND strike = $7 AND "right" = $8 ` +
		`AND retired_at IS NULL`
	unretireSQL = `UPDATE master.option_contract SET retired_at = NULL WHERE underlying_id = $1 AND currency = $2 ` +
		`AND exchange = $3 AND trading_class = $4 AND multiplier = $5::numeric AND expiry = $6 AND strike = $7 AND "right" = $8 ` +
		`AND retired_at IS NOT NULL`
)

// PutListing writes the rows in one transaction; see openquote.OptionListingStore.
func (s *store) PutListing(ctx context.Context, rows []openquote.ListingRecord) error {
	if len(rows) == 0 {
		return nil
	}
	return s.inTx(ctx, "put listing", func(tx execer) error {
		for _, r := range rows {
			day, err := parseDay(r.SessionDay)
			if err != nil {
				return err
			}
			exp, err := parseDay(r.Expiry)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, putListingSQL, day, r.UnderlyingID, exp, r.Class, r.Right, r.ConID, r.Strike,
				r.Multiplier, r.Deliverable, r.ListedAt.UTC()); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetRetired sets or clears retired_at of the contracts; see openquote.OptionRetireStore.
func (s *store) SetRetired(ctx context.Context, refs []openquote.OptionRef, retired bool) error {
	if len(refs) == 0 {
		return nil
	}
	q := unretireSQL
	if retired {
		q = retireSQL
	}
	return s.inTx(ctx, "set retired", func(tx execer) error {
		for _, r := range refs {
			exp, err := parseDay(r.Expiry)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, q, r.UnderlyingID, r.Currency, r.Exchange, r.TradingClass, r.Multiplier, exp, r.Strike, r.Right); err != nil {
				return err
			}
		}
		return nil
	})
}

// lastListedSQL arguments: conid, strike. max() over no row is one NULL row.
const lastListedSQL = `SELECT max(session_day) FROM master.option_listing WHERE conid = $1 AND strike = $2::numeric`

// LastListedDay returns the latest session day the conid was listed with the strike; see openquote.OptionListingStore.
func (s *store) LastListedDay(ctx context.Context, conID int64, strike string) (contracts.Day, bool, error) {
	var day *time.Time
	err := s.selectRows(ctx, "last listed day", lastListedSQL, []any{conID, strike}, func(sc scanner) error {
		return sc.Scan(&day)
	})
	if err != nil || day == nil {
		return "", false, err
	}
	return dayOf(*day), true, nil
}
