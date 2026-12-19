package optionopen

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
)

// spotRefreshTimeout bounds the one extra underlying snapshot a name gets as its batch starts.
const spotRefreshTimeout = 10 * time.Second

// refreshSpot takes the stock's price again as the batch starts, so that the rows carry the price of this moment; the
// plan and the band were made from the first one. A failed or empty read keeps the old price and its stamp.
func (c *Core) refreshSpot(ctx context.Context, st *runState, u broker.Contract, old float64, oldTs *time.Time) (float64, *time.Time) {
	if ctx.Err() != nil || st.dead || c.budgetSpent(st) {
		return old, oldTs
	}
	rctx, cancel := context.WithTimeout(ctx, spotRefreshTimeout)
	defer cancel()
	if s, ts, _, err := c.spot(rctx, st, u, false); err == nil && s > 0 {
		return s, ts
	}
	return old, oldTs
}
