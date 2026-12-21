package liquidity_page

import (
	"fmt"
	"math"

	"github.com/andrewrong/optdesk/internal/compute"
)

// The reference ranges of the share of reserves (percent), from the 2025 New York Fed research. The cuts are
// estimates; they are the same in every window.
const (
	cutTight      = 8.0  // below: scarce
	cutAmple      = 10.0 // below: tight
	cutTransition = 12.0 // below: ample
	cutAbundant   = 13.0 // from here: abundant
	axisTop       = 16.0 // the outer edges of the top and bottom ranges reach at least these scale ticks
	axisBottom    = 7.0
	stressDay     = "2019-09-18" // the repo market stress week, shown on the lowest range
)

// refRange is one range of the reference: its kind, its name and the span in words.
type refRange struct {
	kind, name, span string
	from, to         float64
}

// refRanges are the five ranges from the lowest to the highest; lo and hi are the outer edges.
func refRanges(lo, hi float64, stress string) []refRange {
	scarce := zhRangeScarce
	if stress != "" {
		scarce = fmt.Sprintf(zhRangeScarceDay, stress)
	}
	return []refRange{
		{"scarce", scarce, zhRangeScarce, lo, cutTight},
		{"tight", zhRangeTight, zhRangeTightSpan, cutTight, cutAmple},
		{"ample", zhRangeAmple, zhRangeAmpleSpan, cutAmple, cutTransition},
		{"transition", zhRangeTransition, zhRangeTransitionSpan, cutTransition, cutAbundant},
		{"abundant", zhRangeAbundant, zhRangeAbundantSpan, cutAbundant, hi},
	}
}

// rangeOf is the range the share v is in.
func rangeOf(v float64) refRange {
	v = math.Round(v*10) / 10 // the page shows one decimal; the range must agree with it
	rs := refRanges(0, 0, "")
	for _, r := range rs {
		if v < r.to {
			return r
		}
	}
	return rs[len(rs)-1]
}

// refBands are the reference ranges of the ratio chart of a window holding the points s.
func (b *build) refBands(s compute.Series) []bandJSON {
	lo, hi := axisBottom, axisTop
	if len(s) > 0 {
		lo, hi = math.Min(lo, windowLow(s).Value), math.Max(hi, windowHigh(s).Value)
	}
	stress := ""
	if v, ok := valueOn(b.ratioSeries(), stressDay); ok {
		stress = pct1(v)
	}
	var out []bandJSON
	for _, r := range refRanges(lo, hi, stress) {
		out = append(out, bandJSON{From: r.from, To: r.to, Label: r.name, Kind: r.kind})
	}
	return out
}
