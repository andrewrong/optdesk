package liquidity_page

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// hyYears is how far back the high-yield spread is drawn; it is stored from 2023-12 only.
const hyYears = 3

func (b *build) q4() questionJSON {
	d1 := windowed("d1", zhQ41, "line", b.chartD1)
	d2 := windowed("d2", zhQ42, "line", b.chartD2)
	return questionJSON{ID: "q4", Title: titleQ4, Summary: d1.Windows[defaultWindow].Summary + d2.Windows[defaultWindow].Summary,
		Charts: []chartSetJSON{d1, d2}}
}

// eventMarkers are the events of events.toml inside the window whose day has a point of s; the marker sits on it.
func eventMarkers(s compute.Series, w window, day contracts.Day) []markerJSON {
	if w.Years != 0 && w.Years < 5 {
		return nil
	}
	evs, _ := loadEvents() // Build has already refused a broken events.toml
	from := w.from(day)
	var out []markerJSON
	for _, e := range evs {
		if v, ok := valueOn(s, e.Day); ok && e.Day >= from && e.Day <= day {
			out = append(out, markerJSON{Day: e.Day, Value: v, Kind: "event", Text: string(e.Day) + " " + e.Text})
		}
	}
	return out
}

func (b *build) chartD1(w window) chartJSON {
	c := newChart("%")
	baaAll := b.data["BAA10Y"]
	baa := clip(baaAll, w.from(b.in.Day))
	hy := clip(clipTo(b.data["BAMLH0A0HYM2"], b.in.Day, hyYears), w.from(b.in.Day))
	c.Markers = append(extremes(zhChartD11, baa, pct2), extremes(zhSpreadCard1, hy, pct2)...)
	c.Markers = append(c.Markers, eventMarkers(baaAll, w, b.in.Day)...)
	keep := map[contracts.Day]bool{}
	for _, m := range c.Markers {
		keep[m.Day] = true
	}
	if w.Years == 0 || w.Years >= 5 {
		baa, hy = thin(baa, keep), thin(hy, keep)
	}
	c.Series = []seriesJSON{seriesOf("hy", zhChartD12, hy), seriesOf("baa10y", zhChartD13, baa)}
	c.Summary = zhChartD14 + noData + zhHero4
	if p, ok := lastPoint(hy); ok {
		c.Summary = fmt.Sprintf(zhChartD15, p.Day, pct2(p.Value))
		c.Evidence = append(c.Evidence, evidenceJSON{"BAMLH0A0HYM2", p.Day, p.Value})
		if hi, ok := windowHigh(hy); ok {
			c.Summary += fmt.Sprintf(zhChartD16, w.words(), pct2(hi.Value), hi.Day)
		}
		c.Summary += zhHero4
	}
	if p, ok := lastPoint(baa); ok {
		c.Evidence = append(c.Evidence, evidenceJSON{"BAA10Y", p.Day, p.Value})
		c.Summary = c.Summary + fmt.Sprintf(zhChartD17, p.Day, pct2(p.Value))
	}
	return c
}

func windowHigh(s compute.Series) (compute.Point, bool) {
	if len(s) == 0 {
		return compute.Point{}, false
	}
	hi := s[0]
	for _, p := range s {
		if p.Value > hi.Value {
			hi = p
		}
	}
	return hi, true
}

func (b *build) chartD2(w window) chartJSON {
	c := newChart(zhChartD21)
	all := b.data["VIXCLS"]
	s := clip(all, w.from(b.in.Day))
	f := func(v float64) string { return fmt.Sprintf("%.1f", v) }
	c.Markers = append(extremes(zhQ42, s, f), eventMarkers(all, w, b.in.Day)...)
	keep := map[contracts.Day]bool{}
	for _, m := range c.Markers {
		keep[m.Day] = true
	}
	if w.Years == 0 || w.Years >= 5 {
		s = thin(s, keep)
	}
	c.Series = []seriesJSON{seriesOf("vix", zhChartD22, s)}
	c.Summary = zhQ42 + noData + zhHero4
	if p, ok := lastPoint(s); ok {
		c.Evidence = []evidenceJSON{{"VIXCLS", p.Day, p.Value}}
		c.Summary = fmt.Sprintf(zhChartD23, p.Day, f(p.Value))
	}
	return c
}
