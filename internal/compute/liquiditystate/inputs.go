package liquiditystate

import (
	"slices"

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
// as-of day is more than StaleBusinessDays XNYS business days old (business days after the point, up
// to and including the as-of day).
func inputGaps(r Rules, in api.Input) []api.Gap {
	var gaps []api.Gap
	for _, id := range api.Required {
		p, ok := latestAtOrBefore(in.Series[id], in.Day)
		if !ok {
			gaps = append(gaps, api.Gap{Series: id, Why: "missing"})
			continue
		}
		age := 0
		for _, d := range in.BusinessDays {
			if d > p.Day && d <= in.Day {
				age++
			}
		}
		if age > r.StaleBusinessDays {
			gaps = append(gaps, api.Gap{Series: id, Why: "stale", Day: p.Day})
		}
	}
	return gaps
}
