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
	a1 := windowed("a1", zhQ11, "line", b.chartA1)
	a2 := windowed("a2", zhQ12, "line", b.chartA2)
	return questionJSON{ID: "q1", Title: titleQ1, Summary: b.q1Summary(), Charts: []chartSetJSON{a1, a2}}
}

func (b *build) chartA1(w window) chartJSON {
	c := newChart(zhChartA11)
	c.Summary = zhNoteA1
	res := clip(b.data["WRBWFRBL"], w.from(b.in.Day))
	rrp := clip(b.rrpOnWednesdays(), w.from(b.in.Day))
	c.Series = []seriesJSON{seriesOf("reserves", zhChartA12, res), seriesOf("rrp", zhChartA13, rrp)}
	r, ok := lastPoint(res)
	if !ok {
		return c
	}
	c.Markers = highAndNow("", zhChartA14, res)
	c.Markers = append(c.Markers, highAndNow("rrp", zhChartA15, rrp)...)
	c.Evidence = []evidenceJSON{{"WRBWFRBL", r.Day, r.Value}}
	if q, ok := lastPoint(rrp); ok {
		c.Evidence = append(c.Evidence, evidenceJSON{"RRPONTSYD", q.Day, q.Value})
	}
	return c
}

// highAndNow are the high and the latest point of s as markers of the series named series (empty for the main
// panel); what is the words before the amount.
func highAndNow(series, now string, s compute.Series) []markerJSON {
	if len(s) == 0 {
		return nil
	}
	hi := windowHigh(s)
	last := s[len(s)-1]
	return []markerJSON{
		{Day: hi.Day, Value: hi.Value, Kind: "high", Series: series, Text: zhExtremes2 + now + yi(hi.Value)},
		{Day: last.Day, Value: last.Value, Kind: "now", Series: series, Text: zhExtremes4 + now + yi(last.Value)},
	}
}

func (b *build) chartA2(w window) chartJSON {
	c := newChart("%")
	c.Summary = zhNoteA2
	s := clip(b.ratioSeries(), w.from(b.in.Day))
	c.Series = []seriesJSON{seriesOf("ratio", zhChartA21, s)}
	now, ok := lastPoint(s)
	if !ok {
		return c
	}
	c.Markers = extremes("", s, pct1)
	c.Bands = b.refBands(s)
	c.Evidence = []evidenceJSON{{"WRBWFRBL/TLAACBW027SBOG", now.Day, now.Value}}
	return c
}

// q1Summary says where the share of reserves stands in the default window: low, middle or high third.
func (b *build) q1Summary() string {
	w := windowByKey(defaultWindow)
	s := clip(b.ratioSeries(), w.from(b.in.Day))
	now, ok := lastPoint(s)
	if !ok {
		return fmt.Sprintf(zhNoData, zhQ12)
	}
	hi, lo := windowHigh(s), windowLow(s)
	r := rangeOf(now.Value)
	pos := zhPosMid
	switch third := (now.Value - lo.Value) / (hi.Value - lo.Value); {
	case hi.Value == lo.Value:
	case third < 1.0/3:
		pos = zhPosLow
	case third > 2.0/3:
		pos = zhPosHigh
	}
	return fmt.Sprintf(zhSumQ1, pct1(now.Value), w.words(), pct1(lo.Value), pct1(hi.Value), pos) +
		fmt.Sprintf(zhSumQ1Range, r.span)
}
