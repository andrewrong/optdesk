package liquiditystate

import (
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// latestAtOrBefore is the newest point of s on or before day.
func latestAtOrBefore(s compute.Series, day contracts.Day) (compute.Point, bool) {
	for _, v := range slices.Backward(s) {
		if v.Day <= day {
			return v, true
		}
	}
	return compute.Point{}, false
}

// inputGaps lists the required series that have no point, or whose newest point on or before the
// as-of day is more than StaleDays calendar days old.
func inputGaps(r Rules, in api.Input, day time.Time) []api.Gap {
	var gaps []api.Gap
	for _, id := range api.Required {
		p, ok := latestAtOrBefore(in.Series[id], in.Day)
		if !ok {
			gaps = append(gaps, api.Gap{Series: id, Why: "missing"})
			continue
		}
		d, err := time.Parse(dayLayout, string(p.Day))
		if err != nil || int(day.Sub(d).Hours()/24) > r.StaleDays {
			gaps = append(gaps, api.Gap{Series: id, Why: "stale", Day: p.Day})
		}
	}
	return gaps
}
