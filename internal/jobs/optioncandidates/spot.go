package optioncandidates

import "time"

// The marks that say where the spot of a row came from, which session its chain is from, and that it has none.
const (
	markSpotChain      = "spot_chain"
	markSpotOpenPrefix = "spot_open:"
	markChainDayPrefix = "chain_day:"
	markNoSpot         = "no_spot"
)

// sessionWindow is the regular session of one day of the calendar of the job. A zero window holds no instant.
type sessionWindow struct{ open, close time.Time }

func (w sessionWindow) contains(t time.Time) bool {
	return !w.open.IsZero() && !t.Before(w.open) && !t.After(w.close)
}

// capture is the part of a chosen option capture that carries the price of the underlying.
type capture struct {
	price      *float64
	eventTs    *time.Time
	receivedAt time.Time
}

// spotOf is the underlying_price of the newest received capture that has a price whose underlying_event_ts is inside
// the window. Each capture is the one chosen for its option row, so the price is the one of the same capture as the
// quote. found is false when none qualifies.
func spotOf(caps []capture, w sessionWindow) (price string, found bool) {
	var best *capture
	for i := range caps {
		c := &caps[i]
		if c.price == nil || c.eventTs == nil || !w.contains(*c.eventTs) {
			continue
		}
		if best == nil || c.receivedAt.After(best.receivedAt) {
			best = c
		}
	}
	if best == nil {
		return "", false
	}
	return optText(best.price), true
}
