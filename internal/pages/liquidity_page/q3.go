package liquidity_page

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// spreadFrom is the first day IORB exists; the spread chart starts there.
const spreadFrom = contracts.Day("2021-07-29")

// spreadSeries is SOFR minus IORB in basis points on the days both are stored.
func (b *build) spreadSeries() compute.Series {
	return clip(sub(b.data["SOFR"], b.data["IORB"], 100), spreadFrom)
}

func (b *build) q3() questionJSON {
	cs := windowed("c", zhQ31, "line", b.chartC)
	return questionJSON{ID: "q3", Title: titleQ3, Summary: cs.Windows[defaultWindow].Summary, Charts: []chartSetJSON{cs}}
}

func (b *build) chartC(w window) chartJSON {
	c := newChart("bp")
	s := clip(b.spreadSeries(), w.from(b.in.Day))
	srf := clip(b.data["RPONTTLD"], spreadFrom)
	srf = clip(srf, w.from(b.in.Day))
	c.RefLines = []refLineJSON{{0, zhChartC1, "IORB"}}
	now, ok := lastPoint(s)
	if !ok {
		c.Series = []seriesJSON{seriesOf("spread", zhChartC2, s), seriesOf("srf", zhChartC3, srf)}
		c.Summary = zhChartC4 + noData + zhHero4
		return c
	}
	c.Markers = extremes(zhChartC5, s, bp)
	keep := map[contracts.Day]bool{}
	for _, m := range c.Markers {
		keep[m.Day] = true
	}
	if w.Years == 0 || w.Years >= 5 {
		s, srf = thin(s, keep), thin(srf, keep)
	}
	c.Series = []seriesJSON{seriesOf("spread", zhChartC2, s), seriesOf("srf", zhChartC3, srf)}
	for _, cd := range b.cal {
		if cd.Day >= s[0].Day && cd.Day <= now.Day {
			c.ShadeDays = append(c.ShadeDays, shadeJSON(cd))
		}
	}
	hi, lo := c.Markers[0], c.Markers[1]
	c.Evidence = []evidenceJSON{{"SOFR-IORB", now.Day, now.Value}}
	c.Summary = fmt.Sprintf(zhChartC6,
		bp(now.Value), now.Day, w.words(), bp(hi.Value), hi.Day, b.dayKind(hi.Day), bp(lo.Value), lo.Day, b.dayKind(lo.Day))
	if v, ok := lastPoint(srf); ok {
		c.Evidence = append(c.Evidence, evidenceJSON{"RPONTTLD", v.Day, v.Value})
		c.Summary += fmt.Sprintf(zhChartC7, v.Day, yi(v.Value))
	}
	return c
}

// dayKind says whether day is a calendar day, in words.
func (b *build) dayKind(day contracts.Day) string {
	if k, ok := kindOf(b.cal, day); ok {
		return zhDayKind1 + kindWords(k)
	}
	return zhDayKind2
}
