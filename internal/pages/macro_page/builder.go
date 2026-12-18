// Package macro_page builds the page.macro_page.v1 view model from stored series points, and
// page.macro_page.v2 when its Config has a Liquidity function. The ease and the events are
// named gaps, so the page is always partial. The page formats stored values and the figures
// its Liquidity function returns and computes nothing itself (rounding for display aside); it
// reads no clock and makes no request.
package macro_page

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/store/vol"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/gapview"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
)

const (
	dayLayout  = "2006-01-02"
	timeLayout = "2006-01-02T15:04:05-07:00"

	// lookbackDays is how far before day each series is read: beyond the monthly freshness limit, so a monthly series inside it is read.
	lookbackDays = 60
	// maxIndicators is the maxItems of the indicators array in the schema.
	maxIndicators = 20
)

var (
	idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

	notes = []string{
		noteEventDates,
		noteLatestPeriod,
	}
)

// Indicator is one configured row; an empty DetailHref is written as null.
type Indicator struct {
	SeriesID   string
	Name       string
	SourceText string
	DetailHref string
}

// Config carries the identity of the run and the rows of the page. Zone is the owner's zone.
type Config struct {
	RunID      string
	BuildID    string
	Scope      string
	Zone       *time.Location
	Indicators []Indicator
	// Groups is optional: the grouped rows of the Indicators card, written after Indicators with the fields group,
	// change_text, data_day and hint (indicators.go). Empty keeps the payload as it is.
	Groups []Group
	// Window is optional: the option window in days and whether the owner stored it. With it, Build writes the lead
	// block and days_to and in_window on each event (lead.go). Nil keeps the payload as it is.
	Window WindowFunc
	// Read is optional. Nil keeps the page as it is: the ease is a no_data gap. With it,
	// Build may read stored readings through it; an error of Read is an error of Build,
	// never a gap.
	Read compute.ReadingFunc
	// Events is optional. Nil keeps the page as it is: no event rows, the events gap and the old title.
	// With it, Build lists the stored events of the window (EventPastDays, EventFutureDays) and the gaps in them (events.go); an
	// error of Events is an error of Build, never a gap.
	Events macroevent.Reader
	// EventPastDays and EventFutureDays are the days before and after the page day that the event table lists
	// (macro-events Decision 10). Zero takes the default of 7 each; the title says the days.
	EventPastDays, EventFutureDays int
	// Liquidity is optional. Nil keeps the page as it is (page.macro_page.v1, no liquidity field, no series read
	// for the block). With it, Build reads the fourteen series of liquidityapi.Input, calls it once and writes
	// page.macro_page.v2 with the funding and credit block (liquidity.go). LiquidityParams and Net go into its
	// Input. An error of a read is an error of Build, never a gap.
	// Gaps is optional: the store's gap reader. A series is stale when the gap definition (expected observations
	// minus valid stored values) says an observation is overdue; nil judges nothing stale.
	Gaps            gapview.Reader
	Liquidity       liquidityapi.Func
	LiquidityParams liquidityapi.Params
	Net             liquidityapi.NetFunc
	// Views is optional and needs Liquidity. Nil keeps page.macro_page.v2. With it Build writes page.macro_page.v4: the
	// three rows level, drain and tightness after the lines and taps (liquidity_views.go).
	Views ViewsFunc
	// Card is optional and needs Views. With it Build writes liquidity_card (the tightness state word, the headline
	// sentence and the link to /liquidity); an error of Card leaves the field out. Nil writes none.
	Card CardFunc
	// Vol is optional: the priority reader of VIX, VXN and RVX (store/vol). With it the index_iv lead row reads each
	// part from the preferred source per day and prints the source it used. Nil reads FRED alone and prints none.
	Vol vol.Reader
}

type gap struct {
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

type figure struct {
	Value float64 `json:"value"`
	Text  string  `json:"text"`
	Unit  string  `json:"unit"`
}

type indicatorRow struct {
	Name       string  `json:"name"`
	Latest     any     `json:"latest"`
	Status     string  `json:"status"`
	Label      string  `json:"label"`
	SourceText string  `json:"source_text"`
	DetailHref *string `json:"detail_href"`
	// Written only for the rows of a group.
	Group      string  `json:"group,omitempty"`
	ChangeText *string `json:"change_text,omitempty"`
	DataDay    *string `json:"data_day,omitempty"`
	Hint       string  `json:"hint,omitempty"`
}

type sourceTime struct {
	Source   string `json:"source"`
	DataTime string `json:"data_time"`
}

type staleLabel struct {
	DataTime   string `json:"data_time"`
	StaleAfter string `json:"stale_after"`
	Text       string `json:"text"`
}

type viewModel struct {
	Schema        string       `json:"schema"`
	SchemaVersion int          `json:"schema_version"`
	RunID         string       `json:"run_id"`
	BuildID       string       `json:"build_id"`
	Scope         string       `json:"scope"`
	GeneratedAt   string       `json:"generated_at"`
	DataTimes     []sourceTime `json:"data_times"`
	RunStatus     string       `json:"run_status"`
	Title         string       `json:"title"`
	Sentence      string       `json:"sentence"`
	EaseTitle     string       `json:"ease_title"`
	EventsTitle   string       `json:"events_title"`
	// Written only with an Events reader: the hint of the previous and actual columns.
	EventsHint      string         `json:"events_hint,omitempty"`
	IndicatorsTitle string         `json:"indicators_title"`
	NotesTitle      string         `json:"notes_title"`
	Ease            any            `json:"ease"`
	Events          []eventRow     `json:"events"`
	Indicators      []indicatorRow `json:"indicators"`
	Notes           []string       `json:"notes"`
	Gaps            []gap          `json:"gaps"`
	Stale           staleLabel     `json:"stale"`
	// Written only with a Liquidity function (version 2).
	LiquidityTitle string          `json:"liquidity_title,omitempty"`
	Liquidity      *liquidityBlock `json:"liquidity,omitempty"`
	// Written only with a Card function that answered.
	LiquidityCard *liquidityCard `json:"liquidity_card,omitempty"`
	// Written only with a Window function.
	Lead   *lead `json:"lead,omitempty"`
	events []macroevent.Event
}

func validate(c Config) error {
	if c.Zone == nil {
		return fmt.Errorf("macro_page: nil zone")
	}
	for name, v := range map[string]string{"run_id": c.RunID, "build_id": c.BuildID, "scope": c.Scope} {
		if !idPattern.MatchString(v) {
			return fmt.Errorf("macro_page: bad %s %q", name, v)
		}
	}
	all := slices.Clone(c.Indicators)
	for _, g := range c.Groups {
		all = append(all, g.Indicators...)
	}
	if len(all) == 0 {
		return fmt.Errorf("macro_page: no indicators")
	}
	if len(all) > maxIndicators {
		return fmt.Errorf("macro_page: %d indicators, at most %d", len(all), maxIndicators)
	}
	for i, ind := range all {
		if ind.SeriesID == "" || ind.Name == "" {
			return fmt.Errorf("macro_page: indicator %d has an empty series id or name", i)
		}
	}
	return nil
}

// Build returns the page.macro_page.v1 JSON (v2 with c.Liquidity) for day, read from r. The page is partial: the
// events are a no_data gap, and so is the ease unless c.Read returns a stored macro.ease
// reading with a value. generatedAt is written in c.Zone.
func Build(ctx context.Context, r store.SeriesReader, c Config, day contracts.Day, generatedAt time.Time) ([]byte, error) {
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return nil, fmt.Errorf("macro_page: bad day %q: %w", day, err)
	}
	if err := validate(c); err != nil {
		return nil, err
	}
	if r == nil { // a missing reader reads no series: every figure is a gap, never a panic
		r = noSeries{}
	}
	from := contracts.Day(d.AddDate(0, 0, -lookbackDays).Format(dayLayout))
	vm := viewModel{
		Schema:          "macro_page",
		SchemaVersion:   1,
		RunID:           c.RunID,
		BuildID:         c.BuildID,
		Scope:           c.Scope,
		GeneratedAt:     generatedAt.In(c.Zone).Format(timeLayout),
		DataTimes:       []sourceTime{},
		RunStatus:       "partial",
		Title:           title,
		Sentence:        sentenceNone,
		EaseTitle:       easeTitle,
		EventsTitle:     eventsTitle,
		IndicatorsTitle: indicatorsTitle,
		NotesTitle:      notesTitle,
		Ease:            gap{Reason: "no_data", Text: textEaseNoData},
		Events:          []eventRow{},
		Indicators:      []indicatorRow{},
		Notes:           notes,
		Gaps: []gap{
			{Reason: "no_data", Text: textEaseNoData},
			{Reason: "no_data", Text: textCalendarNoData},
		},
	}
	eventGaps, err := withEvents(ctx, r, c, d, &vm)
	if err != nil {
		return nil, err
	}
	if c.Read != nil {
		block, reading, err := easeFor(ctx, c, d)
		if err != nil {
			return nil, err
		}
		if block != nil {
			vm.Ease = block
			vm.Sentence = sentenceNoEase
			if c.Events != nil {
				vm.Sentence = sentenceEaseEv
			}
			vm.Gaps = vm.Gaps[1:]
			vm.DataTimes = append(vm.DataTimes, sourceTime{Source: "macro_ease", DataTime: midnight(reading.dataDay, c.Zone)})
		}
	}
	vm.Gaps = append(vm.Gaps, eventGaps...)
	if err := withLiquidity(ctx, r, c, d, &vm); err != nil {
		return nil, err
	}
	late, err := lateOf(ctx, c.Gaps, d)
	if err != nil {
		// The gap read only judges staleness: a failure leaves every series unjudged and the page lists why.
		slog.Warn("macro page gap read failed; no series judged stale", "component", "macro_page", "error", err.Error())
		vm.Gaps = append(vm.Gaps, gap{Reason: "missing_input", Text: fmt.Sprintf(gapReadFailed, err)})
	}
	var stale []string
	oldest, err := withIndicators(ctx, r, c, d, from, late, &vm, &stale)
	if err != nil {
		return nil, err
	}
	oldest, err = withGroupsAndLead(ctx, r, c, d, generatedAt, &vm, oldest, late, &stale)
	if err != nil {
		return nil, err
	}
	vm.Stale = staleOf(d, oldest, stale, c.Zone)
	return json.Marshal(vm)
}

// withIndicators appends the rows of c.Indicators with their data times and returns the oldest data day; the names of
// the stale ones are added to stale.
func withIndicators(ctx context.Context, r store.SeriesReader, c Config, d time.Time, from contracts.Day,
	late lateness, vm *viewModel, stale *[]string) (*staleSrc, error) {
	var oldest *staleSrc
	for _, ind := range c.Indicators {
		rows, err := r.SeriesPoints(ctx, ind.SeriesID, from, contracts.Day(d.Format(dayLayout)))
		if err != nil {
			return nil, fmt.Errorf("macro_page: read %s: %w", ind.SeriesID, err)
		}
		latest := latestPoint(rows, d)
		var last time.Time
		if latest != nil {
			last = latest.ObservationDate.Time
		}
		isLate := latest != nil && late.stale(ind.SeriesID, last)
		vm.Indicators = append(vm.Indicators, row(ind, latest, isLate))
		if isLate {
			*stale = append(*stale, ind.Name)
		}
		if latest != nil {
			oldest = noteData(vm, c.Zone, oldest, ind.SeriesID, ind.Name, last, true)
		}
	}
	return oldest, nil
}

// staleSrc is the series that holds the oldest data day.
type staleSrc struct {
	day  time.Time
	id   string
	name string
}

// staleOf is the stale label: the oldest latest observation of the indicators, else the page day. The text says
// "late" when and only when a series is stale by the gap definition (stale names them), the same answer as the rows.
func staleOf(d time.Time, oldest *staleSrc, stale []string, zone *time.Location) staleLabel {
	base, text := d, textNoDataDay
	if oldest != nil {
		base = oldest.day
		text = fmt.Sprintf(textDataDayLagFmt, base.Format("01-02"), oldest.name)
	}
	if len(stale) > 0 {
		text = fmt.Sprintf(textDataDayLateFmt, base.Format("01-02"), strings.Join(stale, zhListSep))
	}
	return staleLabel{
		DataTime:   midnight(base, zone),
		StaleAfter: time.Date(base.Year(), base.Month(), base.Day()+staleAfterDays, 9, 30, 0, 0, zone).Format(timeLayout),
		Text:       text,
	}
}

func midnight(t time.Time, zone *time.Location) string {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, zone).Format(timeLayout)
}

// latestPoint drops the rows first published after d, keeps the greatest RealtimeStart per
// observation date, and returns the kept row of the latest date that has a value.
func latestPoint(rows []contracts.SeriesPoint, d time.Time) *contracts.SeriesPoint {
	kept := map[string]contracts.SeriesPoint{}
	for _, p := range rows {
		if p.RealtimeStart.After(d) {
			continue
		}
		k := p.ObservationDate.Format(dayLayout)
		if cur, ok := kept[k]; !ok || p.RealtimeStart.After(cur.RealtimeStart.Time) {
			kept[k] = p
		}
	}
	var best *contracts.SeriesPoint
	for _, p := range kept {
		if p.Value == nil {
			continue
		}
		if best == nil || p.ObservationDate.After(best.ObservationDate.Time) {
			p := p
			best = &p
		}
	}
	return best
}

func row(ind Indicator, latest *contracts.SeriesPoint, late bool) indicatorRow {
	out := indicatorRow{Name: ind.Name, SourceText: ind.SourceText}
	if ind.DetailHref != "" {
		h := ind.DetailHref
		out.DetailHref = &h
	}
	switch {
	case latest == nil:
		out.Latest = gap{Reason: "no_data", Text: textNoDataYet}
		out.Status, out.Label = "missing", "n/a"
		return out
	case string(latest.Unit) != "percent":
		out.Latest = gap{Reason: "missing_input", Text: gapUnitUnknown}
	default:
		v := *latest.Value
		out.Latest = figure{Value: v, Text: strconv.FormatFloat(v, 'f', -1, 64) + "%", Unit: "percent"}
	}
	if late {
		out.Status, out.Label = "late", labelLate
	} else {
		out.Status, out.Label = "good", labelOnTime
	}
	return out
}

// noteData adds the data time of a series to vm and, when it counts for the stale label, moves oldest back to it.
func noteData(vm *viewModel, zone *time.Location, oldest *staleSrc, id, name string, obs time.Time, counts bool) *staleSrc {
	vm.DataTimes = append(vm.DataTimes, sourceTime{Source: id, DataTime: midnight(obs, zone)})
	if counts && (oldest == nil || obs.Before(oldest.day)) {
		return &staleSrc{day: obs, id: id, name: name}
	}
	return oldest
}

// withGroupsAndLead appends the grouped rows, with their data times (a monthly or weekly series is listed but does not set the
// stale label) and, with c.Window, writes the event flags and the lead block. It returns the oldest data day.
func withGroupsAndLead(ctx context.Context, r store.SeriesReader, c Config, d, generatedAt time.Time,
	vm *viewModel, oldest *staleSrc, late lateness, stale *[]string) (*staleSrc, error) {
	grouped, days, err := buildGroups(ctx, r, c.Groups, d, late)
	if err != nil {
		return nil, err
	}
	vm.Indicators = append(vm.Indicators, grouped...)
	for _, g := range days {
		if g.late {
			*stale = append(*stale, g.name)
		}
		oldest = noteData(vm, c.Zone, oldest, g.id, g.name, g.day, !g.monthly && !g.weekly)
	}
	if c.Window == nil {
		return oldest, nil
	}
	window, stored := windowOf(ctx, c, generatedAt)
	markWindow(vm.Events, d, window)
	vm.Lead, err = buildLead(ctx, r, c.Vol, vm.events, d, window, stored)
	return oldest, err
}

// noSeries is the reader of a nil SeriesReader: it holds no points.
type noSeries struct{}

func (noSeries) SeriesPoints(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SeriesPoint, error) {
	return nil, nil
}
