package liquidity_page

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// dayPoint is one point of a series; it marshals as [day, value].
type dayPoint struct {
	Day   contracts.Day
	Value float64
}

func (p dayPoint) MarshalJSON() ([]byte, error) { return json.Marshal([]any{p.Day, p.Value}) }

type seriesJSON struct {
	Key    string     `json:"key"`
	Label  string     `json:"label"`
	Points []dayPoint `json:"points"`
	Note   string     `json:"note,omitempty"`
}

type bandJSON struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Label string  `json:"label"`
	Kind  string  `json:"kind,omitempty"`
}

type gapJSON struct {
	From  contracts.Day `json:"from"`
	To    contracts.Day `json:"to"`
	Label string        `json:"label"`
}

type refLineJSON struct {
	Value  float64 `json:"value"`
	Label  string  `json:"label"`
	Source string  `json:"source"`
}

type markerJSON struct {
	Day   contracts.Day `json:"day"`
	Value float64       `json:"value"`
	Text  string        `json:"text"`
	Kind  string        `json:"kind"`
	// Series names the series a marker belongs to; empty is the main panel.
	Series string `json:"series,omitempty"`
}

type shadeJSON struct {
	Day  contracts.Day `json:"day"`
	Kind string        `json:"kind"`
}

type evidenceJSON struct {
	Series string        `json:"series"`
	Day    contracts.Day `json:"day"`
	Value  float64       `json:"value"`
}

// chartJSON is the one shape of every chart.
type chartJSON struct {
	Unit      string         `json:"unit"`
	Series    []seriesJSON   `json:"series"`
	Bands     []bandJSON     `json:"bands"`
	RefLines  []refLineJSON  `json:"ref_lines"`
	Markers   []markerJSON   `json:"markers"`
	ShadeDays []shadeJSON    `json:"shade_days"`
	Summary   string         `json:"summary"`
	Evidence  []evidenceJSON `json:"evidence"`
	Gaps      []gapJSON      `json:"gaps,omitempty"`
}

func newChart(unit string) chartJSON {
	return chartJSON{Unit: unit, Series: []seriesJSON{}, Bands: []bandJSON{}, RefLines: []refLineJSON{},
		Markers: []markerJSON{}, ShadeDays: []shadeJSON{}, Evidence: []evidenceJSON{}}
}

type chartSetJSON struct {
	ID            string               `json:"id"`
	Title         string               `json:"title"`
	Shape         string               `json:"shape"`
	DefaultWindow string               `json:"default_window"`
	Windows       map[string]chartJSON `json:"windows"`
}

// window is one of the spans a chart is cut to: 1y, 2y, 5y or all. Years is 0 for all.
type window struct {
	Key   string
	Years int
}

var windows = []window{{"1y", 1}, {"2y", 2}, {"5y", 5}, {"all", 0}}

const defaultWindow = "2y"

// windowByKey is the window of a key; an unknown key is the whole history.
func windowByKey(key string) window {
	for _, w := range windows {
		if w.Key == key {
			return w
		}
	}
	return window{Key: "all"}
}

// from is the first day of the window ending on day; empty for all.
func (w window) from(day contracts.Day) contracts.Day {
	if w.Years == 0 {
		return ""
	}
	t, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return ""
	}
	return dayOf(t.AddDate(-w.Years, 0, 0))
}

// words says the span in a sentence, for example "the last 2 years" or "the whole history".
func (w window) words() string {
	if w.Years == 0 {
		return zhWords1
	}
	return fmt.Sprintf(zhWords2, w.Years)
}

// clip keeps the points from day on (all of them for an empty day).
func clip(s compute.Series, from contracts.Day) compute.Series {
	for i, p := range s {
		if p.Day >= from {
			return s[i:]
		}
	}
	return nil
}

// thin keeps the last point of every week plus the first, the last and the days in keep, so a long daily
// series stays small. The points keep their stored values.
func thin(s compute.Series, keep map[contracts.Day]bool) compute.Series {
	if len(s) < 3 {
		return s
	}
	out := compute.Series{s[0]}
	for i := 1; i < len(s)-1; i++ {
		if keep[s[i].Day] || weekOf(s[i].Day) != weekOf(s[i+1].Day) {
			out = append(out, s[i])
		}
	}
	return append(out, s[len(s)-1])
}

func weekOf(d contracts.Day) string {
	t, err := time.Parse(dayLayout, string(d))
	if err != nil {
		return string(d)
	}
	y, w := t.ISOWeek()
	return fmt.Sprintf("%d-%02d", y, w)
}

func points(s compute.Series) []dayPoint {
	out := make([]dayPoint, len(s))
	for i, p := range s {
		out[i] = dayPoint{p.Day, p.Value}
	}
	return out
}

func seriesOf(key, label string, s compute.Series) seriesJSON {
	return seriesJSON{Key: key, Label: label, Points: points(s)}
}

// extremes are the high, the low and the latest point of s as markers; fmtv writes a value with its unit.
func extremes(name string, s compute.Series, fmtv func(float64) string) []markerJSON {
	if len(s) == 0 {
		return nil
	}
	hi, lo := s[0], s[0]
	for _, p := range s {
		if p.Value > hi.Value {
			hi = p
		}
		if p.Value < lo.Value {
			lo = p
		}
	}
	now := s[len(s)-1]
	mk := func(p compute.Point, kind, what string) markerJSON {
		return markerJSON{Day: p.Day, Value: p.Value, Kind: kind, Text: fmt.Sprintf(zhExtremes1, name, what, fmtv(p.Value), p.Day)}
	}
	return []markerJSON{mk(hi, "high", zhExtremes2), mk(lo, "low", zhExtremes3), mk(now, "now", zhExtremes4)}
}

func lastPoint(s compute.Series) (compute.Point, bool) {
	if len(s) == 0 {
		return compute.Point{}, false
	}
	return s[len(s)-1], true
}

func valueOn(s compute.Series, day contracts.Day) (float64, bool) {
	for _, p := range s {
		if p.Day == day {
			return p.Value, true
		}
	}
	return 0, false
}

// groupInt writes a whole number with thousands separators.
func groupInt(v float64) string {
	n := int64(math.Round(v))
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

func yi(v float64) string   { return groupInt(v) + zhYi1 }
func pct1(v float64) string { return fmt.Sprintf("%.1f%%", v) }
func pct2(v float64) string { return fmt.Sprintf("%.2f%%", v) }
func bp(v float64) string   { return fmt.Sprintf("%.0f bp", v) }

func sub(a, b compute.Series, scale float64) compute.Series {
	var out compute.Series
	j := 0
	for _, p := range a {
		for j < len(b) && b[j].Day < p.Day {
			j++
		}
		if j < len(b) && b[j].Day == p.Day {
			out = append(out, compute.Point{Day: p.Day, Value: math.Round((p.Value-b[j].Value)*scale*100) / 100})
		}
	}
	return out
}
