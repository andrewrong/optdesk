package liquidity_page

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute"
)

// ratioSeries is reserves over total bank assets, in percent, on the days both are stored.
func (b *build) ratioSeries() compute.Series {
	var out compute.Series
	for _, a := range b.data["TLAACBW027SBOG"] {
		if r, ok := valueOn(b.data["WRBWFRBL"], a.Day); ok && a.Value > 0 {
			out = append(out, compute.Point{Day: a.Day, Value: 100 * r / a.Value})
		}
	}
	return out
}

// rrpOnWednesdays is the reverse repo level on the days of the reserves series.
func (b *build) rrpOnWednesdays() compute.Series {
	var out compute.Series
	for _, r := range b.data["WRBWFRBL"] {
		if v, ok := valueOn(b.data["RRPONTSYD"], r.Day); ok {
			out = append(out, compute.Point{Day: r.Day, Value: v})
		}
	}
	return out
}

func (b *build) q1() questionJSON {
	a1 := windowed("a1", zhQ11, "stack_area", b.chartA1)
	a2 := windowed("a2", zhQ12, "line", b.chartA2)
	return questionJSON{ID: "q1", Title: titleQ1, Summary: a2.Windows[defaultWindow].Summary, Charts: []chartSetJSON{a1, a2}}
}

func (b *build) chartA1(w window) chartJSON {
	c := newChart(zhChartA11)
	res := clip(b.data["WRBWFRBL"], w.from(b.in.Day))
	rrp := clip(b.rrpOnWednesdays(), w.from(b.in.Day))
	c.Series = []seriesJSON{seriesOf("reserves", zhChartA12, res), seriesOf("rrp", zhChartA13, rrp)}
	r, ok := lastPoint(res)
	if !ok {
		c.Summary = zhChartA12 + noData + zhHero4
		return c
	}
	c.Markers = []markerJSON{{Day: r.Day, Value: r.Value, Kind: "now", Text: zhChartA14 + yi(r.Value)}}
	c.Evidence = []evidenceJSON{{"WRBWFRBL", r.Day, r.Value}}
	c.Summary = fmt.Sprintf(zhChartA15, r.Day, yi(r.Value))
	if q, ok := lastPoint(rrp); ok {
		c.Evidence = append(c.Evidence, evidenceJSON{"RRPONTSYD", q.Day, q.Value})
		c.Summary += fmt.Sprintf(zhChartA16, q.Day, yi(q.Value))
	}
	c.Summary += zhChartA17
	return c
}

func (b *build) chartA2(w window) chartJSON {
	c := newChart("%")
	s := clip(b.ratioSeries(), w.from(b.in.Day))
	c.Series = []seriesJSON{seriesOf("ratio", zhChartA21, s)}
	now, ok := lastPoint(s)
	if !ok {
		c.Summary = zhQ12 + noData + zhHero4
		return c
	}
	c.Markers = extremes(zhChartA22, s, pct1)
	hi, lo := c.Markers[0], c.Markers[1]
	c.Bands = []bandJSON{{From: lo.Value, To: hi.Value, Label: zhChartA23 + w.words() + zhChartA24}}
	c.Evidence = []evidenceJSON{{"WRBWFRBL/TLAACBW027SBOG", now.Day, now.Value}}
	c.Summary = fmt.Sprintf(zhChartA25,
		pct1(now.Value), now.Day, w.words(), pct1(hi.Value), hi.Day, pct1(lo.Value), lo.Day)
	return c
}
