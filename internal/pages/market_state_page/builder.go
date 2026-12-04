package market_state_page

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/store/vol"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	"github.com/andrewrong/optdesk/internal/compute/marketstateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	dayLayout  = "2006-01-02"
	timeLayout = "2006-01-02T15:04:05-07:00"
	// staleDisplayDays is the display limit of the stale label (the limit of market_page).
	staleDisplayDays = 4
	// seriesBackDays is how far back the FRED series are read; the high-yield series starts at the floor day.
	seriesBackDays = 1500
	highYieldFloor = "2000-01-01"
)

// Series ids read from the store.
const (
	seriesSP500 = "SP500"
	seriesVIX   = "VIXCLS"
	seriesVXV   = "VXVCLS"
	seriesHY    = "BAMLH0A0HYM2"
)

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type sourceTime struct {
	Source   string `json:"source"`
	DataTime string `json:"data_time"`
}

type staleLabel struct {
	DataTime string `json:"data_time"`
	IsStale  bool   `json:"is_stale"`
	Text     string `json:"text"`
}

type gap struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

type figure struct {
	Kind  string      `json:"kind"`
	Value json.Number `json:"value"`
	Text  string      `json:"text"`
	Unit  string      `json:"unit"`
}

type percentile struct {
	Text   string `json:"text"`
	Window string `json:"window"`
}

type marketRow struct {
	ID         string      `json:"id"`
	Label      string      `json:"label"`
	Figure     any         `json:"figure"`
	Window     string      `json:"window"`
	Day        any         `json:"day"`
	Percentile *percentile `json:"percentile,omitempty"`
	History    any         `json:"history"`
	// Range and Hint come from ranges.toml; a range is a notice only and never a page gap.
	Range any    `json:"range,omitempty"`
	Hint  string `json:"hint,omitempty"`
	// PriceChart is set on the row sp500_vs_200d only.
	PriceChart *priceChart `json:"price_chart,omitempty"`
}

type marketBlock struct {
	Title string      `json:"title"`
	Rows  []marketRow `json:"rows"`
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
	Stale         *staleLabel  `json:"stale"`
	Title         string       `json:"title"`
	Notes         []string     `json:"notes"`
	Gaps          []gap        `json:"gaps"`
	Day           string       `json:"day"`
	Freshness     string       `json:"freshness_text"`
	Market        marketBlock  `json:"market"`
	Sectors       sectorBlock  `json:"sectors"`
	GlobalAssets  *globalBlock `json:"global_assets,omitempty"`
	VolGap        *volGap      `json:"vol_gap,omitempty"`
	// BarsSource and BarsSourceNote are left out when every bar is ibkr.
	BarsSource     string `json:"bars_source,omitempty"`
	BarsSourceNote string `json:"bars_source_note,omitempty"`
}

// Build returns the page.market_state_page.v2 JSON for day. Series come from r, readings from
// c.Readings, bars from c.Bars; the figures are copied from c.Market and c.Liquidity and only
// shifted and rounded as decimal text. A reader error is an error of Build, never a Gap.
func Build(ctx context.Context, c Config, r store.SeriesReader, day contracts.Day, generatedAt time.Time) ([]byte, error) {
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return nil, fmt.Errorf("market_state_page: bad day %q: %w", day, err)
	}
	if err := validate(c, r); err != nil {
		return nil, err
	}
	in := marketstateapi.Input{Day: day, Figures: c.Figures, Units: c.Units, Rules: c.Rules, Indicators: c.Indicators, Params: c.MarketParams}
	lq := liquidityapi.Input{Day: day, Params: c.LiquidityParams}
	var volSrc volSources
	if c.Market != nil || c.Liquidity != nil {
		var err error
		if volSrc, err = readSeries(ctx, c.Vol, r, d, &in, &lq); err != nil {
			return nil, err
		}
	}
	bars, nd, err := readBarInputs(ctx, c, d)
	if err != nil {
		return nil, err
	}
	in.NDX = nd.series
	if bars.ok {
		in.Benchmark, in.Funds, in.Industry = bars.bench, bars.funds, bars.industry
	}
	var ms marketstateapi.Result
	if c.Market != nil {
		ms = c.Market(in)
	}
	var lr liquidityapi.Result
	if c.Liquidity != nil {
		lr = c.Liquidity(lq)
	}
	rd, err := readReadings(ctx, c, d)
	if err != nil {
		return nil, err
	}
	rows, days := buildRows(c, rd, nd, ms, lr)
	vg, err := attachChart(ctx, c, d, rows, ms)
	if err != nil {
		return nil, err
	}
	ga := buildGlobal(c, bars, day)
	if ga.DataDay != "" {
		days.add(spySymbol, ga.DataDay)
	}
	sec := buildSectors(c, ms, bars.ok && c.Market != nil)
	if sec.EndDayText != "" {
		days.add(spySymbol, sec.EndDayText)
	}
	vm := viewModel{
		Schema: "market_state_page", SchemaVersion: 2,
		RunID: c.RunID, BuildID: c.BuildID, Scope: c.Scope,
		GeneratedAt: generatedAt.In(c.Zone).Format(timeLayout),
		DataTimes:   []sourceTime{}, RunStatus: "ok",
		Title: pageTitle, Notes: volNotes(volSrc), Day: string(day),
		Freshness:    freshnessText(sec.EndDayText),
		Market:       marketBlock{Title: marketTitle, Rows: rows},
		Sectors:      sec.sectorBlock,
		GlobalAssets: ga.globalBlock,
		VolGap:       vg,
	}
	vm.BarsSource, vm.BarsSourceNote = barsSourceOf(bars, nd)
	vm.Gaps = collectGaps(vm)
	if len(vm.Gaps) > 0 {
		vm.RunStatus = "partial"
	}
	vm.DataTimes, vm.Stale = dataTimesOf(days, d, c.Zone)
	return json.Marshal(vm)
}

// dataTimesOf lists the data day per source and labels the oldest one.
func dataTimesOf(days dataDays, d time.Time, zone *time.Location) ([]sourceTime, *staleLabel) {
	out := []sourceTime{}
	var oldest time.Time
	for _, s := range days.sources() {
		t, err := time.Parse(dayLayout, days[s])
		if err != nil {
			continue
		}
		out = append(out, sourceTime{Source: s, DataTime: midnight(t, zone)})
		if oldest.IsZero() || t.Before(oldest) {
			oldest = t
		}
	}
	if oldest.IsZero() {
		return out, nil
	}
	return out, &staleLabel{
		DataTime: midnight(oldest, zone),
		IsStale:  int(d.Sub(oldest).Hours()/24) > staleDisplayDays,
		Text:     staleLabelPrefix + oldest.Format("01-02"),
	}
}

func validate(c Config, r store.SeriesReader) error {
	if c.Zone == nil {
		return errors.New("market_state_page: nil zone")
	}
	if r == nil {
		return errors.New("market_state_page: nil series reader")
	}
	for name, v := range map[string]string{"run_id": c.RunID, "build_id": c.BuildID, "scope": c.Scope} {
		if !idPattern.MatchString(v) {
			return fmt.Errorf("market_state_page: bad %s %q", name, v)
		}
	}
	return nil
}

// volSources is the source of the newest day of VIX and VIX3M; empty when they were read from FRED alone.
type volSources struct{ vix, vxv vol.Source }

// volNotes is the notes of the page: the source each of VIX and VIX3M was read from, none without a vol reader.
func volNotes(v volSources) []string {
	if v.vix == "" && v.vxv == "" {
		return []string{}
	}
	return []string{fmt.Sprintf(volSourceNote, volLabel(v.vix), volLabel(v.vxv))}
}

func volLabel(s vol.Source) string {
	switch s {
	case vol.SourceFred:
		return labelFred
	case vol.SourceIBKR:
		return labelIBKR
	}
	return labelNone
}

// readSeries reads the four series into the inputs of both figure functions. With vr, VIXCLS and VXVCLS are read
// per day from the preferred source and the source of their newest day is returned; SP500 and the high-yield series
// stay on FRED.
func readSeries(ctx context.Context, vr vol.Reader, r store.SeriesReader, d time.Time, in *marketstateapi.Input, lq *liquidityapi.Input) (volSources, error) {
	from := contracts.Day(d.AddDate(0, 0, -seriesBackDays).Format(dayLayout))
	to := contracts.Day(d.Format(dayLayout))
	get := func(id string, f contracts.Day) (compute.Series, error) {
		rows, err := r.SeriesPoints(ctx, id, f, to)
		if err != nil {
			return nil, fmt.Errorf("market_state_page: read %s: %w", id, err)
		}
		return seriesOf(rows, d), nil
	}
	getVol := func(id string) (compute.Series, vol.Source, error) {
		if vr == nil {
			s, err := get(id, from)
			return s, "", err
		}
		pts, err := vr.VolPoints(ctx, id, from, to)
		if err != nil {
			return nil, "", fmt.Errorf("market_state_page: read %s: %w", id, err)
		}
		var out compute.Series
		var src vol.Source
		for _, p := range pts {
			out = append(out, compute.Point{Day: p.Day, Value: p.Value})
			src = p.Source
		}
		return out, src, nil
	}
	var (
		err error
		v   volSources
	)
	if in.SP500, err = get(seriesSP500, from); err != nil {
		return v, err
	}
	if in.VIXCLS, v.vix, err = getVol(seriesVIX); err != nil {
		return v, err
	}
	if in.VXVCLS, v.vxv, err = getVol(seriesVXV); err != nil {
		return v, err
	}
	if in.BAMLH0A0HYM2, err = get(seriesHY, highYieldFloor); err != nil {
		return v, err
	}
	lq.BAMLH0A0HYM2 = in.BAMLH0A0HYM2
	return v, nil
}

// seriesOf keeps, per observation date, the row of the greatest RealtimeStart not after d, drops
// rows with no value or a status other than present, and returns the days ascending.
func seriesOf(rows []contracts.SeriesPoint, d time.Time) compute.Series {
	kept := map[string]contracts.SeriesPoint{}
	for _, p := range rows {
		if p.RealtimeStart.After(d) || (p.Status != "" && p.Status != "present") {
			continue
		}
		k := p.ObservationDate.Format(dayLayout)
		if cur, ok := kept[k]; !ok || p.RealtimeStart.After(cur.RealtimeStart.Time) {
			kept[k] = p
		}
	}
	days := make([]string, 0, len(kept))
	for k, p := range kept {
		if p.Value != nil {
			days = append(days, k)
		}
	}
	if len(days) == 0 {
		return nil
	}
	slices.Sort(days)
	out := make(compute.Series, 0, len(days))
	for _, k := range days {
		out = append(out, compute.Point{Day: contracts.Day(k), Value: *kept[k].Value})
	}
	return out
}

// dataDays holds the newest data day (ISO text) per source.
type dataDays map[string]string

func (m dataDays) add(source, day string) {
	if day == "" {
		return
	}
	if cur, ok := m[source]; !ok || day > cur {
		m[source] = day
	}
}

func (m dataDays) sources() []string {
	out := make([]string, 0, len(m))
	for s := range m {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

func midnight(t time.Time, zone *time.Location) string {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, zone).Format(timeLayout)
}

// freshnessText says what the figures are and how old each source is.
func freshnessText(endDay string) string {
	last := freshnessNone
	if t, err := time.Parse(dayLayout, endDay); err == nil {
		last = t.Format("Mon") + " " + endDay
	}
	return freshnessHead + last + freshnessTail
}

// collectGaps copies the Gap objects of the market rows and the end day in page order.
func collectGaps(vm viewModel) []gap {
	out := []gap{}
	for _, row := range vm.Market.Rows {
		if g, ok := row.Figure.(gap); ok {
			out = append(out, g)
		}
		if g, ok := row.History.(gap); ok {
			out = append(out, g)
		}
	}
	if g, ok := vm.Sectors.EndDay.(gap); ok {
		out = append(out, g)
	}
	if vm.GlobalAssets != nil {
		out = append(out, vm.GlobalAssets.gaps()...)
	}
	return out
}

// attachChart sets price_chart on the first row (sp500_vs_200d) and returns the volatility block.
func attachChart(ctx context.Context, c Config, d time.Time, rows []marketRow, ms marketstateapi.Result) (*volGap, error) {
	if c.Market != nil && len(rows) > 0 {
		rows[0].PriceChart = priceChartOf(ms.History)
	}
	return buildVolGap(ctx, c, d)
}

// barsSourceOf is the source of the bars and its note; both are empty when every bar is ibkr.
func barsSourceOf(b barsIn, nd ndxRead) (string, string) {
	if kind, note := shared.BarSourceOf(append(slices.Clone(b.rows), nd.rows...)); kind != shared.BarSourceIbkr {
		return kind, note
	}
	return "", ""
}
