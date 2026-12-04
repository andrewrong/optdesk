// Package vol declares the read of the volatility indices VIX, VXN, RVX and VIX3M from the preferred source of a
// priority table (obs.series_point of FRED, or obs.price_bar of IBKR). It holds declarations only; the
// implementation is internal/store/volpg.
package vol

import (
	"context"
	"errors"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Source is where a value came from.
type Source string

const (
	// SourceFred is a FRED series in obs.series_point.
	SourceFred Source = "fred"
	// SourceIBKR is an index in obs.price_bar.
	SourceIBKR Source = "ibkr"
)

// DivergenceTolerance is the relative difference above which two sources are said to diverge on a day.
const DivergenceTolerance = 0.005

// Point is the value of one day, the source it was read from and whether the other source had a value that
// differs from it by more than DivergenceTolerance.
type Point struct {
	Day      contracts.Day
	Value    float64
	Source   Source
	Diverged bool
}

// ErrUnknownSeries is the error of VolPoints for a series id that no metric has, so a caller can read it from
// elsewhere.
var ErrUnknownSeries = errors.New("vol: no metric has this series id")

// Reader reads one index per day from its preferred source.
type Reader interface {
	// VolPoints returns the points of the index whose FRED series id is fredID (for example VIXCLS) with day
	// between from and to, both inclusive, ascending by day. The priority table is read at each call, so a change
	// of it applies to the next call. An id that no metric has is ErrUnknownSeries.
	VolPoints(ctx context.Context, fredID string, from, to contracts.Day) ([]Point, error)
}
