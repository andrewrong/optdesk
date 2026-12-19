package liquidity_page

import (
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	changeWeeks = 104  // weeks of the bar chart
	rankYears   = 5    // window of the share and of the reference line
	refQuantile = 0.85 // the dashed line
)

// termKeys name the terms of the split in the chart.
var termKeys = map[string]string{
	liquidityflowapi.WALCL:      "assets",
	liquidityflowapi.WDTGAL:     "tga",
	liquidityflowapi.WLRRAFOIAL: "foreign_repo",
	"WLRRAL-WLRRAFOIAL":         "other_repo",
	liquidityflowapi.WLFN:       "currency",
	"residual":                  "residual",
}

func (b *build) q2() questionJSON {
	b1, s1 := b.chartB1()
	b2, rank := b.chartB2()
	return questionJSON{ID: "q2", Title: titleQ2, Summary: b.q2Summary(s1, rank),
		Charts: []chartSetJSON{single("b1", zhQ21, "waterfall", b1), single("b2", zhQ22, "bars", b2)}}
}

// wednesdayObs is the observations of a Wednesday for the weekly split, from the series stored in yi of dollars.
func (b *build) wednesdayObs(day contracts.Day, ids []string) liquidityflowapi.Week {
	w := liquidityflowapi.Week{}
	for _, id := range ids {
		if v, ok := valueOn(b.data[id], day); ok {
			w[id] = liquidityflowapi.Observation{Series: id, Day: day, Value: int64(math.Round(v * usdPerYi))}
		}
	}
	return w
}

// latestWednesday is the newest day of the reserves series.
func (b *build) latestWednesday() (contracts.Day, bool) {
	p, ok := lastPoint(b.data["WRBWFRBL"])
	return p.Day, ok
}

// splitWords is what the weekly split says of the biggest term, the same sentence part for the page summary.
type splitWords struct {
	change float64 // change of reserves in yi
	big    string  // the biggest term in words; empty when the split is not available
}

func (b *build) chartB1() (chartJSON, splitWords) {
	c := newChart(zhChartA11)
	c.Summary = zhNoteB1
	cur, ok := b.latestWednesday()
	t, err := time.Parse(dayLayout, string(cur))
	if !ok || err != nil || b.in.Flow == nil {
		return c, splitWords{}
	}
	prev := dayOf(t.AddDate(0, 0, -7))
	res := b.in.Flow(liquidityflowapi.Input{Prev: prev, Cur: cur,
		PrevWeek: b.wednesdayObs(prev, liquidityflowapi.FlowSeries), CurWeek: b.wednesdayObs(cur, liquidityflowapi.FlowSeries)})
	if !res.Available {
		return c, splitWords{}
	}
	startLevel := float64(b.wednesdayObs(prev, []string{"WRBWFRBL"})["WRBWFRBL"].Value) / usdPerYi
	endLevel := float64(b.wednesdayObs(cur, []string{"WRBWFRBL"})["WRBWFRBL"].Value) / usdPerYi
	c.Series = append(c.Series, seriesJSON{Key: "start", Label: zhChartB13, Points: []dayPoint{{prev, startLevel}}})
	big := res.Terms[0]
	for _, tm := range res.Terms {
		v := float64(tm.Contribution) / usdPerYi
		c.Series = append(c.Series, seriesJSON{Key: termKeys[tm.Series], Label: tm.Name, Points: []dayPoint{{cur, v}}})
		if math.Abs(float64(tm.Contribution)) > math.Abs(float64(big.Contribution)) {
			big = tm
		}
		c.Evidence = append(c.Evidence, evidenceJSON{tm.Series, cur, v})
	}
	c.Series = append(c.Series, seriesJSON{Key: "end", Label: zhChartB14, Points: []dayPoint{{cur, endLevel}}})
	c.Markers = []markerJSON{{Day: cur, Value: endLevel, Kind: "now", Text: zhChartB15 + yi(endLevel)}}
	return c, splitWords{change: float64(res.ReserveChange) / usdPerYi, big: termWords(big)}
}

// termWords says the effect of one term of the split on reserves. The Treasury account is worded as the account:
// its contribution to reserves is negative when the account grew.
func termWords(tm liquidityflowapi.Term) string {
	v := float64(tm.Contribution) / usdPerYi
	if tm.Series == liquidityflowapi.WDTGAL {
		if tm.Contribution <= 0 {
			return fmt.Sprintf(zhSumQ2TGAUp, groupInt(math.Abs(v)))
		}
		return fmt.Sprintf(zhSumQ2TGADown, groupInt(math.Abs(v)))
	}
	return fmt.Sprintf(zhSumQ2Other, tm.Name, direction(v), groupInt(math.Abs(v)))
}

func direction(v float64) string {
	if v < 0 {
		return zhDecrease
	}
	return zhIncrease
}

// q2Summary joins the weekly change, its biggest term and the rank of the change among the earlier weeks.
func (b *build) q2Summary(split splitWords, rank string) string {
	if split.big == "" {
		if rank == "" {
			return fmt.Sprintf(zhNoData, zhQ21)
		}
		return rank
	}
	return fmt.Sprintf(zhSumQ2Head, direction(split.change), groupInt(math.Abs(split.change))) +
		fmt.Sprintf(zhSumQ2Big, split.big) + zhSumQ2Sep + rank
}

// weeklyChanges are the changes between Wednesdays one week apart, dated by the later one.
func weeklyChanges(s compute.Series) compute.Series {
	var out compute.Series
	for i := 1; i < len(s); i++ {
		if oneWeekApart(s[i-1].Day, s[i].Day) {
			out = append(out, compute.Point{Day: s[i].Day, Value: s[i].Value - s[i-1].Value})
		}
	}
	return out
}

// quantile is the nearest-rank quantile of the absolute values of s.
func quantile(s compute.Series, q float64) float64 {
	abs := make([]float64, len(s))
	for i, p := range s {
		abs[i] = math.Abs(p.Value)
	}
	slices.Sort(abs)
	return abs[int(math.Ceil(q*float64(len(abs))))-1]
}

func (b *build) chartB2() (chartJSON, string) {
	c := newChart(zhChartA11)
	c.Summary = zhNoteB2
	all := weeklyChanges(b.data["WRBWFRBL"])
	if len(all) == 0 {
		return c, ""
	}
	recent := all[max(0, len(all)-changeWeeks):]
	c.Series = []seriesJSON{seriesOf("change", zhChartB21, recent)}
	cur := all[len(all)-1]
	c.Evidence = []evidenceJSON{{"WRBWFRBL", cur.Day, cur.Value}}
	c.Markers = []markerJSON{{Day: cur.Day, Value: cur.Value, Kind: "now", Text: zhChartB22 + signed(cur.Value) + zhYi1}}
	if hist := clipTo(all, b.in.Day, rankYears); len(hist) > 0 {
		v := quantile(hist, refQuantile)
		src := fmt.Sprintf(zhChartB23, rankYears)
		c.RefLines = []refLineJSON{{v, zhChartB24 + groupInt(v) + zhYi1, src}, {-v, zhChartB25 + groupInt(v) + zhYi1, src}}
	}
	for _, p := range recent {
		if k, ok := weekCalendarKind(b.cal, p.Day); ok {
			c.ShadeDays = append(c.ShadeDays, shadeJSON{p.Day, k})
		}
	}
	r, ok := weeklyRank(b.data["WRBWFRBL"], cur.Day, rankYears)
	if !ok {
		return c, fmt.Sprintf(zhSumQ2NoRank, rankYears)
	}
	return c, r.Clause()
}

// clipTo keeps the points of the `years` years up to day.
func clipTo(s compute.Series, day contracts.Day, years int) compute.Series {
	return clip(s, window{Years: years}.from(day))
}

// weekCalendarKind is the tax day or quarter end inside the week that ends on the Wednesday day.
func weekCalendarKind(cal []calDay, day contracts.Day) (string, bool) {
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return "", false
	}
	from := dayOf(t.AddDate(0, 0, -6))
	for _, c := range cal {
		if c.Day >= from && c.Day <= day && (c.Kind == kindTaxDay || c.Kind == kindQuarterEnd) {
			return c.Kind, true
		}
	}
	return "", false
}
