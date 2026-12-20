package liquidity_page

import (
	"fmt"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func (b *build) q4() questionJSON {
	d1 := windowed("d1", zhQ41, "line", b.chartD1)
	d2 := windowed("d2", zhQ42, "line", b.chartD2)
	return questionJSON{ID: "q4", Title: titleQ4, Summary: b.q4Summary(),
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
	c.Summary = zhNoteD1
	baaAll := b.data["BAA10Y"]
	baa := clip(baaAll, w.from(b.in.Day))
	hy := clip(b.data["BAMLH0A0HYM2"], w.from(b.in.Day))
	c.Markers = append(extremes(zhChartD11, baa, pct2), extremes(zhChartD1HY, hy, pct2)...)
	c.Markers = append(c.Markers, eventMarkers(baaAll, w, b.in.Day)...)
	keep := map[contracts.Day]bool{}
	for _, m := range c.Markers {
		keep[m.Day] = true
	}
	if w.Years == 0 || w.Years >= 5 {
		baa, hy = thin(baa, keep), thin(hy, keep)
	}
	c.Series = []seriesJSON{seriesOf("hy", zhChartD12, hy), seriesOf("baa10y", zhChartD13, baa)}
	c.Gaps = hyGaps(w.from(b.in.Day), baaAll, b.data["BAMLH0A0HYM2"])
	if p, ok := lastPoint(hy); ok {
		c.Evidence = append(c.Evidence, evidenceJSON{"BAMLH0A0HYM2", p.Day, p.Value})
	}
	if p, ok := lastPoint(baa); ok {
		c.Evidence = append(c.Evidence, evidenceJSON{"BAA10Y", p.Day, p.Value})
	}
	return c
}

// hyGaps is the stretch of the window before the first high-yield day, when the window starts earlier (from is
// empty for the whole history, which starts with the Baa series). The source only gives the later days.
func hyGaps(from contracts.Day, baa, hy compute.Series) []gapJSON {
	if len(hy) == 0 {
		return nil
	}
	first := hy[0].Day
	if from == "" && len(baa) > 0 {
		from = baa[0].Day
	}
	if from == "" || from >= first {
		return nil
	}
	return []gapJSON{{From: from, To: first, Label: fmt.Sprintf(zhGapHY, first)}}
}

func windowHigh(s compute.Series) compute.Point {
	hi := s[0]
	for _, p := range s {
		if p.Value > hi.Value {
			hi = p
		}
	}
	return hi
}

func windowLow(s compute.Series) compute.Point {
	lo := s[0]
	for _, p := range s {
		if p.Value < lo.Value {
			lo = p
		}
	}
	return lo
}

func (b *build) chartD2(w window) chartJSON {
	c := newChart(zhChartD21)
	c.Summary = zhNoteD2
	all := b.data["VIXCLS"]
	s := clip(all, w.from(b.in.Day))
	f := func(v float64) string { return fmt.Sprintf("%.1f", v) }
	c.Markers = append(extremes("", s, f), eventMarkers(all, w, b.in.Day)...)
	keep := map[contracts.Day]bool{}
	for _, m := range c.Markers {
		keep[m.Day] = true
	}
	if w.Years == 0 || w.Years >= 5 {
		s = thin(s, keep)
	}
	c.Series = []seriesJSON{seriesOf("vix", zhChartD22, s)}
	if p, ok := lastPoint(s); ok {
		c.Evidence = []evidenceJSON{{"VIXCLS", p.Day, p.Value}}
	}
	return c
}

// q4Summary states the latest high-yield spread, its high in the window, the Baa spread and VIX.
func (b *build) q4Summary() string {
	w := windowByKey(defaultWindow)
	var out string
	hy := clip(b.data["BAMLH0A0HYM2"], w.from(b.in.Day))
	if p, ok := lastPoint(hy); ok {
		out = fmt.Sprintf(zhSumQ4HY, pct2(p.Value))
		out += fmt.Sprintf(zhSumQ4HYHigh, w.words(), pct2(windowHigh(hy).Value)) + zhHeroEnd
	}
	if p, ok := lastPoint(clip(b.data["BAA10Y"], w.from(b.in.Day))); ok {
		out += fmt.Sprintf(zhSumQ4Baa, pct2(p.Value))
	}
	if p, ok := lastPoint(clip(b.data["VIXCLS"], w.from(b.in.Day))); ok {
		out += fmt.Sprintf(zhSumQ4VIX, fmt.Sprintf("%.1f", p.Value))
	}
	if out == "" {
		return fmt.Sprintf(zhNoData, zhQ41)
	}
	return out
}
