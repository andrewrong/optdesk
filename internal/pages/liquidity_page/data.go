// Package liquidity_page builds the page.liquidity_page.v1 view model: a first screen and five questions about
// money in the banking system, each with charts, reference bands, marks and a plain-language sentence made of
// a template and numbers. The page reads stored series and computes nothing that decides a trade; it is background
// only. Amounts are shown in 100-million US dollars (yi), rates in percent, spreads in basis points.
package liquidity_page

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	dayLayout = "2006-01-02"
	// usdPerYi is how many dollars one yi (100 million) is.
	usdPerYi = 1e8
)

// loadSeries reads id between from and to as a series ascending by day. Per observation day it keeps the
// present value of the latest realtime_start; an amount (unit ccy_amount, whole dollars) is converted to yi of dollars,
// every other unit is kept as stored.
func loadSeries(ctx context.Context, r store.SeriesReader, id string, from, to contracts.Day) (compute.Series, error) {
	pts, err := r.SeriesPoints(ctx, id, from, to)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", id, err)
	}
	best := map[contracts.Day]contracts.SeriesPoint{}
	for _, p := range pts {
		if p.Status != "present" || p.Value == nil || math.IsNaN(*p.Value) {
			continue
		}
		d := contracts.Day(p.ObservationDate.Format(dayLayout))
		old, ok := best[d]
		if !ok || p.RealtimeStart.After(old.RealtimeStart.Time) ||
			(p.RealtimeStart.Equal(old.RealtimeStart.Time) && p.PublishedAt.After(old.PublishedAt)) {
			best[d] = p
		}
	}
	out := make(compute.Series, 0, len(best))
	for d, p := range best {
		v := *p.Value
		if p.Unit == "ccy_amount" {
			v /= usdPerYi
		}
		out = append(out, compute.Point{Day: d, Value: v})
	}
	slices.SortFunc(out, func(x, y compute.Point) int { return cmp.Compare(x.Day, y.Day) })
	return out, nil
}
