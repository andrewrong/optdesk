package shared

import (
	"context"
	"fmt"
	"time"
)

// DefaultSpotMaxAge is how old a cached price may be in session before it is marked stale.
const DefaultSpotMaxAge = 3 * time.Minute

// CachedSpot is the row of the spot price cache of one symbol: the price text and the instant the refresh received it.
type CachedSpot struct {
	Price      string
	ReceivedAt time.Time
}

// SpotCache reads the spot price cache. A symbol with no row gives ok false.
type SpotCache interface {
	CachedSpot(ctx context.Context, symbol string) (CachedSpot, bool, error)
}

// MarketState is the state of the market of a symbol at an instant, from the market calendar: whether it is in
// session, and the close of the latest session that has ended (zero when unknown).
type MarketState struct {
	InSession bool
	LastClose time.Time
}

// MarketClock answers MarketState for the market of a symbol.
type MarketClock interface {
	MarketState(ctx context.Context, symbol string, now time.Time) (MarketState, error)
}

// CurrentPrice is the one current price shown on a page: the cached price and its time, and whether it is stale.
type CurrentPrice struct {
	Price string
	At    time.Time
	Stale bool
}

// PriceReader is the one reader of the current price of a symbol. Every page that shows a current price reads it.
// A price is never taken from another source: no cache row is no price.
type PriceReader struct {
	Cache  SpotCache
	Market MarketClock
	Now    func() time.Time
	// MaxAge is the age at which a price in session is stale; zero means DefaultSpotMaxAge.
	MaxAge time.Duration
}

// Current returns the cached price of symbol. In session a price older than MaxAge is stale; with the market
// closed a price received before the close of the latest session is stale, the close price itself is not.
func (r PriceReader) Current(ctx context.Context, symbol string) (CurrentPrice, bool, error) {
	row, ok, err := r.Cache.CachedSpot(ctx, symbol)
	if err != nil || !ok {
		return CurrentPrice{}, false, err
	}
	now := r.Now()
	st, err := r.Market.MarketState(ctx, symbol, now)
	if err != nil {
		return CurrentPrice{}, false, fmt.Errorf("market state of %s: %w", symbol, err)
	}
	maxAge := r.MaxAge
	if maxAge <= 0 {
		maxAge = DefaultSpotMaxAge
	}
	stale := row.ReceivedAt.Before(st.LastClose)
	if st.InSession {
		stale = now.Sub(row.ReceivedAt) > maxAge
	}
	return CurrentPrice{Price: row.Price, At: row.ReceivedAt, Stale: stale}, true, nil
}
