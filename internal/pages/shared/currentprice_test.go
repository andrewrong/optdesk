package shared_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/pages/shared"
)

type fakeCache struct {
	row   shared.CachedSpot
	found bool
	err   error
}

func (f fakeCache) CachedSpot(context.Context, string) (shared.CachedSpot, bool, error) {
	return f.row, f.found, f.err
}

type fakeMarket struct{ st shared.MarketState }

func (f fakeMarket) MarketState(context.Context, string, time.Time) (shared.MarketState, error) {
	return f.st, nil
}

var now = time.Date(2026, 12, 8, 15, 0, 0, 0, time.UTC)

func readerOf(c fakeCache, st shared.MarketState) shared.PriceReader {
	return shared.PriceReader{Cache: c, Market: fakeMarket{st}, Now: func() time.Time { return now }, MaxAge: 3 * time.Minute}
}

// covers: A3
func TestCurrentPriceStaleNoFallback(t *testing.T) {
	t.Parallel()
	old := shared.CachedSpot{Price: "101.5", ReceivedAt: now.Add(-10 * time.Minute)}
	r := readerOf(fakeCache{row: old, found: true}, shared.MarketState{InSession: true})
	got, ok, err := r.Current(context.Background(), "AAPL")
	if err != nil || !ok {
		t.Fatalf("Current = %v, %v, %v", got, ok, err)
	}
	if got.Price != "101.5" || !got.Stale || !got.At.Equal(old.ReceivedAt) {
		t.Errorf("got %+v, want the cached price 101.5 at its time, marked stale", got)
	}
	fresh := old
	fresh.ReceivedAt = now.Add(-2 * time.Minute)
	got, _, _ = readerOf(fakeCache{row: fresh, found: true}, shared.MarketState{InSession: true}).Current(context.Background(), "AAPL")
	if got.Stale {
		t.Errorf("a 2 minute old price in session is stale")
	}
}

// covers: A3
func TestCurrentPriceNoCacheNoPrice(t *testing.T) {
	t.Parallel()
	r := readerOf(fakeCache{}, shared.MarketState{InSession: true})
	got, ok, err := r.Current(context.Background(), "AAPL")
	if err != nil || ok || got.Price != "" {
		t.Errorf("Current = %+v, %v, %v; want no price", got, ok, err)
	}
	r = readerOf(fakeCache{err: errors.New("db")}, shared.MarketState{})
	if _, _, err := r.Current(context.Background(), "AAPL"); err == nil {
		t.Error("a cache error is swallowed")
	}
}

// covers: A4
func TestCurrentPriceCloseNotStale(t *testing.T) {
	t.Parallel()
	closeAt := now.Add(-2 * time.Hour)
	st := shared.MarketState{InSession: false, LastClose: closeAt}
	// received hours ago, after the close: the close price, however old.
	c := shared.CachedSpot{Price: "99", ReceivedAt: closeAt.Add(5 * time.Minute)}
	got, ok, err := readerOf(fakeCache{row: c, found: true}, st).Current(context.Background(), "AAPL")
	if err != nil || !ok || got.Stale {
		t.Errorf("close price after the session = %+v, %v, %v; want not stale", got, ok, err)
	}
	// received before the latest close: from an earlier session.
	c.ReceivedAt = closeAt.Add(-26 * time.Hour)
	got, _, _ = readerOf(fakeCache{row: c, found: true}, st).Current(context.Background(), "AAPL")
	if !got.Stale {
		t.Errorf("price of an earlier session is not stale")
	}
}
