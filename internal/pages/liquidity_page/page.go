package liquidity_page

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// CalendarEvent is one macro event of the next weeks, taken from the macro event calendar.
type CalendarEvent struct {
	Day  contracts.Day
	Text string
}

// Input is everything Build reads. The page reads no clock; the tightness state and the weekly split are
// computed by the caller's functions (liquiditystate.Evaluate, liquidityflow.Explain).
type Input struct {
	RunID  string
	Now    time.Time // built_at
	Day    contracts.Day
	Reader store.SeriesReader
	Flow   liquidityflowapi.Func
	State  ls.Result
	Events []CalendarEvent // macro events; those in the 4 weeks after Day are listed in question 5
}

// seriesFrom is the first day read: the history is stored from 2000.
const seriesFrom = contracts.Day("2000-01-01")

var seriesIDs = []string{
	"WRBWFRBL", "WALCL", "WDTGAL", "WLRRAL", "WLRRAFOIAL", "WLFN", "TLAACBW027SBOG", "RRPONTSYD",
	"SOFR", "IORB", "RPONTTLD", "BAMLH0A0HYM2", "BAA10Y", "VIXCLS",
}

// tableOnlyIDs are re-estimated by their publishers every week: they are read for the indicator table only.
var tableOnlyIDs = []string{"NFCI", "STLFSI4"}

type heroJSON struct {
	State    string     `json:"state"`
	Headline string     `json:"headline"`
	Cards    []cardJSON `json:"cards"`
	Footer   string     `json:"footer"`
}

type cardJSON struct {
	Kind  string         `json:"kind"`
	Title string         `json:"title"`
	Value string         `json:"value"`
	Note  string         `json:"note,omitempty"`
	Day   *contracts.Day `json:"day"`
	Spark []dayPoint     `json:"spark"`
}

type calendarItemJSON struct {
	Day  contracts.Day `json:"day"`
	Kind string        `json:"kind"`
	Text string        `json:"text"`
}

type questionJSON struct {
	ID       string             `json:"id"`
	Title    string             `json:"title"`
	Summary  string             `json:"summary"`
	Charts   []chartSetJSON     `json:"charts"`
	Calendar []calendarItemJSON `json:"calendar,omitempty"`
}

type pageJSON struct {
	Schema        string          `json:"schema"`
	SchemaVersion int             `json:"schema_version"`
	RunID         string          `json:"run_id"`
	BuiltAt       string          `json:"built_at"`
	Day           contracts.Day   `json:"day"`
	Title         string          `json:"title"`
	Hero          heroJSON        `json:"hero"`
	Questions     []questionJSON  `json:"questions"`
	Indicators    []indicatorJSON `json:"indicators"`
}

// build holds what the blocks share: the series read once, the as-of day and the input.
type build struct {
	in   Input
	data map[string]compute.Series
	cal  []calDay // calendar days from 2000 to four weeks after the day
}

// Build is the JSON of page.liquidity_page.v1.
func Build(ctx context.Context, in Input) ([]byte, error) {
	if _, err := loadEvents(); err != nil {
		return nil, fmt.Errorf("liquidity page events: %w", err)
	}
	b := &build{in: in, data: map[string]compute.Series{}}
	for _, id := range seriesIDs {
		s, err := loadSeries(ctx, in.Reader, id, seriesFrom, in.Day)
		if err != nil {
			return nil, err
		}
		b.data[id] = s
	}
	for _, id := range tableOnlyIDs {
		s, err := loadSeries(ctx, in.Reader, id, seriesFrom, in.Day)
		if err != nil {
			return nil, err
		}
		b.data[id] = s
	}
	day, err := time.Parse(dayLayout, string(in.Day))
	if err != nil {
		return nil, fmt.Errorf("liquidity page day %q: %w", in.Day, err)
	}
	b.cal = calendarDays(time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), day.AddDate(0, 0, 28))
	q1, q2, q3, q4, q5 := b.q1(), b.q2(), b.q3(), b.q4(), b.q5(day)
	p := pageJSON{Schema: "liquidity_page", SchemaVersion: 1, RunID: in.RunID, BuiltAt: in.Now.UTC().Format(time.RFC3339),
		Day: in.Day, Title: pageTitle, Hero: b.hero(), Questions: []questionJSON{q1, q2, q3, q4, q5}, Indicators: b.indicators()}
	for _, q := range p.Questions {
		for _, cs := range q.Charts {
			for k, c := range cs.Windows {
				if c.Markers == nil {
					c.Markers = []markerJSON{}
					cs.Windows[k] = c
				}
			}
		}
	}
	if err := checkWords(p); err != nil {
		return nil, err
	}
	return json.Marshal(p)
}

// checkWords refuses a page whose generated sentences hold a banned word.
func checkWords(p pageJSON) error {
	texts := []string{p.Hero.Headline}
	for _, c := range p.Hero.Cards {
		texts = append(texts, c.Note)
	}
	for _, q := range p.Questions {
		texts = append(texts, q.Summary)
		for _, cs := range q.Charts {
			for _, c := range cs.Windows {
				texts = append(texts, c.Summary)
				texts = append(texts, chartTexts(c)...)
			}
		}
	}
	for _, s := range texts {
		if w, bad := bannedWord(s); bad {
			return fmt.Errorf("liquidity page sentence %q holds the banned word %q", s, w)
		}
	}
	return nil
}

// chartTexts are the generated sentences of a chart besides its note: the notes of the terms, the labels of the
// reference ranges and of the gaps.
func chartTexts(c chartJSON) []string {
	var out []string
	for _, s := range c.Series {
		out = append(out, s.Note)
	}
	for _, b := range c.Bands {
		out = append(out, b.Label)
	}
	for _, g := range c.Gaps {
		out = append(out, g.Label)
	}
	return out
}

// windowed builds a chart set whose windows all come from one function of the window.
func windowed(id, title, shape string, f func(w window) chartJSON) chartSetJSON {
	cs := chartSetJSON{ID: id, Title: title, Shape: shape, DefaultWindow: defaultWindow, Windows: map[string]chartJSON{}}
	for _, w := range windows {
		cs.Windows[w.Key] = f(w)
	}
	return cs
}

// single is a chart set with the one window the chart is made for.
func single(id, title, shape string, c chartJSON) chartSetJSON {
	return chartSetJSON{ID: id, Title: title, Shape: shape, DefaultWindow: defaultWindow, Windows: map[string]chartJSON{defaultWindow: c}}
}
