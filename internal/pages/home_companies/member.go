// Package home_companies builds the held companies member of the home page, the document
// page.held_companies_summary.v3. It arranges figures stored as readings (the buy band and the
// owner's own volatility figures) and the owner's hand price text; it computes no formula, reads
// no clock of its own, makes no request and writes nothing. It reads the reading view the way
// companies_page does and imports none of that page: a pages sub-package may import only the
// roots and the declarations-only packages of its depends cell.
// Design: docs/design/pages-real-data.md#12 home-member-companies.
package home_companies

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

const (
	schemaName    = "held_companies_summary"
	schemaVersion = 3

	dayLayout  = "2006-01-02"
	timeLayout = "2006-01-02T15:04:05-07:00"

	bandName = "valuation.buy_band"
	hvName   = "market.hv30_own"
	ivName   = "market.iv_ibkr"
	ivrName  = "market.ivr_ibkr"
	ivpName  = "market.ivp_ibkr"

	// lookbackDays is how far before the day a reading is looked for.
	lookbackDays = 10
	// staleDays is the display limit of the freshness label, as macro_page and market_page.
	staleDays = 4
	maxRows   = 30
	maxText   = 200
)

// Row is one held company. Issuer is the issuer text of the watch list, Market its market (US or
// JP), Symbol the contract symbol, HandPrice the owner's own buy price as text, empty when none;
// it is shown as it is and never parsed or changed. cmd/ot fills the rows from companiesSubjects.
// Issuer may be empty (a fund or a name without a CIK); the row is identified by Market and Symbol.
type Row struct {
	Issuer, Market, Symbol, HandPrice string
	// InstrumentID is the instrument of the symbol; 0 means none.
	InstrumentID int64
	// BandOff and VolatilityOff say the owner's configuration no longer computes the valuation band
	// (fundamentals off or a name that is not active) or the HV30, IV30 and IV percentile (options off
	// or not active); the gap then says so instead of promising a later run. cmd/ot fills them from
	// the stored underlying.
	BandOff, VolatilityOff bool
}

// Config holds the inputs of Build. A nil Read gives a gap on every figure, never a guess. Rows are
// the held companies; the caller has already chosen them. RunID, BuildID and Scope are the identity
// of the home run, which home_page.Compose checks.
type Config struct {
	Zone    *time.Location
	Today   func() contracts.Day
	RunID   string
	BuildID string
	Scope   string
	Rows    []Row
	Read    store.ReadingViewReader
	// Earnings reads the stored earnings dates; nil gives a no_reader gap in the earnings cell.
	Earnings store.EarningsDateReader
	// Bars reads the stored daily closes and Figures makes the compute of the changes; either nil
	// gives a no_reader gap in the day change and the five-day change.
	Bars    bar.PriceBarReader
	Figures blockapi.NewPageFiguresFunc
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
	Tone  string      `json:"tone,omitempty"`
}

type sharpMark struct {
	Kind string `json:"kind"`
}

type volatility struct {
	Source         string `json:"source"`
	Label          string `json:"label"`
	DataDay        string `json:"data_day"`
	HV30           any    `json:"hv30"`
	IV30           any    `json:"iv30"`
	IVP            any    `json:"ivp"`
	Reconciliation string `json:"reconciliation"`
}

type rowOut struct {
	Symbol        string     `json:"symbol"`
	Currency      string     `json:"currency"`
	Price         any        `json:"price"`
	Earnings      any        `json:"earnings"`
	DayChange     any        `json:"day_change"`
	FiveDayChange any        `json:"five_day_change"`
	DaySharp      sharpMark  `json:"day_sharp"`
	FiveDaySharp  sharpMark  `json:"five_day_sharp"`
	Volatility    volatility `json:"volatility"`
}

type column struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type stale struct {
	DataTime string `json:"data_time"`
	IsStale  bool   `json:"is_stale"`
	Text     string `json:"text"`
}

type card struct {
	Title         string   `json:"title"`
	Say           string   `json:"say"`
	Subtitle      string   `json:"subtitle"`
	Stale         stale    `json:"stale"`
	Columns       []column `json:"columns"`
	Rows          []rowOut `json:"rows"`
	SharpNote     string   `json:"sharp_note"`
	Notes         []string `json:"notes"`
	Gaps          []gap    `json:"gaps"`
	DataTimesText string   `json:"data_times_text"`
}

type sourceTime struct {
	Source   string `json:"source"`
	DataTime string `json:"data_time"`
}

type document struct {
	Schema        string       `json:"schema"`
	SchemaVersion int          `json:"schema_version"`
	RunID         string       `json:"run_id"`
	BuildID       string       `json:"build_id"`
	Scope         string       `json:"scope"`
	GeneratedAt   string       `json:"generated_at"`
	DataTimes     []sourceTime `json:"data_times"`
	StaleAfter    string       `json:"stale_after"`
	RunStatus     string       `json:"run_status"`
	Card          card         `json:"card"`
}

var zoneOwner = time.FixedZone("+08:00", 8*3600)

var columns = []column{
	{ID: "company", Label: "Company"}, {ID: "price", Label: "Price line"}, {ID: "earnings", Label: "Earnings"},
	{ID: "day_change", Label: "Day"}, {ID: "five_day_change", Label: "5 days"},
}

// reading is the newest ok reading of a name and subject, with its day.
type reading struct {
	value  string
	day    time.Time
	source string
	// lapsed is set when a later not-ok row of the same name exists: the value is the last ok one and
	// lapsedWhy is the reason word of that row ("" when it names none).
	lapsed    bool
	lapsedWhy string
}

const (
	reasonFewYears = "fewer_than_5_years"
	// reasonNotConfigured is the reason of a figure the owner's configuration no longer computes.
	reasonNotConfigured = "not_configured"
)

const ibkrSource = "IBKR series"

// Build returns the page.held_companies_summary.v3 JSON read through cfg. Each row has the buy band
// reading (valuation.buy_band) as its price with the owner's hand price beside it, and the owner's own
// HV30, IV30 and IV percentile readings. The day changes are read from the stored daily bars; the sharp marks have no stored
// source, so they are gaps, and so is the sharp-move note while no sharpmove readings exist.
// generatedAt is written in +08:00 (the zone of cfg when it is that). A reader error is an error of
// Build, never a gap.
func Build(ctx context.Context, cfg Config, generatedAt time.Time) ([]byte, error) {
	if cfg.Today == nil {
		return nil, fmt.Errorf("home_companies: Config.Today is not set")
	}
	today := cfg.Today()
	day, err := time.Parse(dayLayout, string(today))
	if err != nil {
		return nil, fmt.Errorf("home_companies: bad day %q: %w", today, err)
	}
	zone := cfg.zone(generatedAt)
	doc := document{
		Schema: schemaName, SchemaVersion: schemaVersion,
		RunID: cfg.RunID, BuildID: cfg.BuildID, Scope: cfg.Scope,
		GeneratedAt: generatedAt.In(zone).Format(timeLayout),
		RunStatus:   "ok",
		Card: card{
			Title: "Held companies", Subtitle: "Price line and volatility",
			Columns: columns, Rows: []rowOut{}, Notes: []string{}, Gaps: []gap{},
		},
	}
	rows := cfg.Rows
	if len(rows) > maxRows {
		rows = rows[:maxRows]
		doc.Card.Notes = append(doc.Card.Notes, fmt.Sprintf(noteFirstRows, maxRows, len(cfg.Rows)))
	}
	var inputDays []time.Time
	priced := 0
	for _, r := range rows {
		cur, ok := currencyOf(r.Market)
		if !ok {
			doc.Card.Gaps = append(doc.Card.Gaps, gap{"gap", "no_data", clip(fmt.Sprintf(noCurrencyText, r.Symbol, r.Market))})
			continue
		}
		out, hasPrice, days, err := cfg.rowOf(ctx, r, cur, day)
		if err != nil {
			return nil, err
		}
		if hasPrice {
			priced++
		}
		inputDays = append(inputDays, days...)
		doc.Card.Rows = append(doc.Card.Rows, out)
	}
	if cfg.Read == nil && len(rows) > 0 {
		doc.Card.Gaps = append(doc.Card.Gaps, gap{"gap", "no_reader", "price line and volatility: " + noReaderText})
	}
	doc.Card.Gaps = append(doc.Card.Gaps, gap{"gap", "no_data", "sharp moves: " + sharpGapText})
	doc.Card.SharpNote = sharpNoteText
	if len(doc.Card.Rows) > 0 && priced < len(doc.Card.Rows) {
		doc.RunStatus = "partial"
	}
	// The card date is the oldest input day, never the newest: one fresh input must not vouch for
	// the rest. When the inputs differ the text gives the range.
	dataDay, newest := day, day
	if len(inputDays) > 0 {
		dataDay, newest = inputDays[0], inputDays[0]
		for _, d := range inputDays {
			if d.Before(dataDay) {
				dataDay = d
			}
			if d.After(newest) {
				newest = d
			}
		}
	}
	span := dataDay.Format("01-02")
	if newest.After(dataDay) {
		span += " to " + newest.Format("01-02")
	}
	at := time.Date(dataDay.Year(), dataDay.Month(), dataDay.Day(), 0, 0, 0, 0, zone)
	doc.Card.Stale = stale{
		DataTime: at.Format(timeLayout),
		IsStale:  int(day.Sub(dataDay).Hours()/24) > staleDays,
		Text:     "Data of " + span,
	}
	doc.StaleAfter = time.Date(dataDay.Year(), dataDay.Month(), dataDay.Day()+staleDays, 9, 30, 0, 0, zone).Format(timeLayout)
	doc.DataTimes = []sourceTime{{Source: "held_companies", DataTime: at.Format(timeLayout)}}
	doc.Card.DataTimesText = "Data day " + span
	doc.Card.Say = fmt.Sprintf(sayText, len(doc.Card.Rows), priced)
	return json.Marshal(doc)
}

// rowOf builds one row; days are the days of every input behind it (readings and the daily bar), none
// for an input that is absent.
func (c Config) rowOf(ctx context.Context, r Row, currency string, day time.Time) (out rowOut, hasPrice bool, days []time.Time, err error) {
	var seen time.Time
	out = rowOut{
		Symbol: r.Symbol, Currency: currency,
		DaySharp: sharpMark{Kind: "none"}, FiveDaySharp: sharpMark{Kind: "none"},
	}
	if out.Earnings, err = c.earningsCell(ctx, r.Issuer, day); err != nil {
		return out, false, nil, err
	}
	var barDay time.Time
	if out.DayChange, out.FiveDayChange, barDay, err = c.changeCells(ctx, r, day); err != nil {
		return out, false, nil, err
	}
	if !barDay.IsZero() {
		days = append(days, barDay)
	}
	hand := ""
	if r.HandPrice != "" {
		hand = " · hand " + r.HandPrice
	}
	band, bandReason, err := c.newest(ctx, bandName, r.Symbol, day, r.BandOff)
	if err != nil {
		return out, false, nil, err
	}
	hv, hvReason, err := c.newest(ctx, hvName, r.Symbol, day, r.VolatilityOff)
	if err != nil {
		return out, false, nil, err
	}
	iv, ivReason, err := c.newest(ctx, ivName, r.Symbol, day, r.VolatilityOff)
	if err != nil {
		return out, false, nil, err
	}
	ivp, ivpGap, err := c.ivpOf(ctx, r.Symbol, day)
	if err != nil {
		return out, false, nil, err
	}
	if ivp == nil && r.VolatilityOff {
		ivpGap = mkGap("no_data", "IV percentile: "+notConfiguredText)
	}
	for _, rd := range []*reading{band, hv, iv, ivp} {
		if rd == nil {
			continue
		}
		if rd.lapsed && rd != band {
			// The row marks its own lapse (volatilityFigure); it must not age the whole card.
			continue
		}
		days = append(days, rd.day)
		if rd.day.After(seen) {
			seen = rd.day
		}
	}
	out.Price, hasPrice = c.priceCell(band, bandReason, hand, day)
	dataDay := day
	if !seen.IsZero() {
		dataDay = seen
	}
	label, err := c.volatilityLabel(ctx, r, day, dataDay)
	if err != nil {
		return out, false, nil, err
	}
	ivpFig := c.percent(ivp, day, "IV percentile", ibkrSource)
	if ivp == nil && c.Read != nil {
		ivpFig = ivpGap
	}
	out.Volatility = volatility{
		Source: "own", Label: label,
		DataDay: dataDay.Format(dayLayout), Reconciliation: "not shown",
		HV30: c.volatilityFigure(hv, hvReason, day, "HV30", ""), IV30: c.volatilityFigure(iv, ivReason, day, "IV30", ibkrSource), IVP: ivpFig,
	}
	return out, hasPrice, days, nil
}

// volatilityLabel names the IBKR source of the IV cells and carries the IV rank, which the page has no cell of its own for.
func (c Config) volatilityLabel(ctx context.Context, r Row, day, dataDay time.Time) (string, error) {
	label := "IV from IBKR · " + ivName + " / " + ivrName + " / " + ivpName + " · HV30 hv30_v1"
	ivr, _, err := c.newest(ctx, ivrName, r.Symbol, day, r.VolatilityOff)
	if err != nil {
		return "", err
	}
	if ivr != nil {
		if v, perr := decimal.NewFromString(ivr.value); perr == nil {
			label += " · IV Rank " + v.Shift(2).RoundBank(2).StringFixed(2) + "%"
		}
	}
	return label + " · data day " + dataDay.Format("01-02"), nil
}

// volatilityFigure is the percent figure of an own HV30 or IV30 reading, or the gap that says why it is
// absent.
func (c Config) volatilityFigure(rd *reading, reason string, day time.Time, label, source string) any {
	if c.Read != nil && rd == nil {
		return mkGap("no_data", missingText(label, reason))
	}
	f := c.percent(rd, day, label, source)
	if fig, ok := f.(figure); ok && rd.lapsed {
		fig.Text += " · " + fmt.Sprintf(missingInputText, strings.ReplaceAll(rd.lapsedWhy, "_", " "))
		return fig
	}
	return f
}

// percent writes a stored fraction as a percent figure (two places, half to even), or the gap of a
// reading that is absent.
func (c Config) percent(rd *reading, day time.Time, label, source string) any {
	if c.Read == nil {
		return mkGap("no_reader", label+": "+noReaderText)
	}
	if rd == nil {
		return mkGap("no_data", label+": "+noStoredText)
	}
	v, err := decimal.NewFromString(rd.value)
	if err != nil {
		return mkGap("no_data", label+": "+notNumberText)
	}
	n := v.Shift(2).RoundBank(2)
	text := n.StringFixed(2) + "%"
	if source != "" {
		text += " · " + source
	}
	if rd.day.Before(day) {
		text += " · " + rd.day.Format("01-02")
	}
	return figure{Kind: "value", Value: json.Number(n.StringFixed(2)), Text: text, Unit: "percent", Tone: "none"}
}

// newest returns the newest ok reading of name for symbol within the lookback of day, nil when none
// or when no reader is set. When there is none it also returns the reason tag of the newest not-ok row
// of the same name inside the lookback, "" when that row has no tag or there is no row.
func (c Config) newest(ctx context.Context, name, symbol string, day time.Time, off bool) (*reading, string, error) {
	rows, err := c.rowsOf(ctx, name, symbol, day)
	if err != nil {
		return nil, "", err
	}
	if rd := newestOK(rows); rd != nil {
		if last := rows[len(rows)-1]; last.State != "ok" && last.Day.After(rd.day) {
			rd.lapsed, rd.lapsedWhy = true, cmp.Or(reasonOf(rows), "unknown")
		}
		return rd, "", nil
	}
	if off {
		return nil, reasonNotConfigured, nil
	}
	return nil, reasonOf(rows), nil
}

// reasonOf returns the reason tag of the newest not-ok row.
func reasonOf(rows []contracts.ReadingRecord) string {
	for _, r := range slices.Backward(rows) {
		if r.State == "ok" {
			continue
		}
		for _, p := range r.Parameters {
			if p.Param == "reason" && p.ValueTag != nil {
				return *p.ValueTag
			}
		}
		return ""
	}
	return ""
}

// missingText is the gap sentence of a reading that is not stored ok: the reason when a not-ok row
// names one, else that it is not computed yet.
func missingText(label, reason string) string {
	if reason == reasonNotConfigured {
		return label + ": " + notConfiguredText
	}
	if reason == "" {
		return label + ": " + notComputedText
	}
	return label + ": " + fmt.Sprintf(missingInputText, strings.ReplaceAll(reason, "_", " "))
}

// bandGapText is the gap sentence of the buy band.
func bandGapText(reason string) string {
	if reason == reasonFewYears {
		return "valuation band: " + bandFewYearsText
	}
	return missingText("valuation band", reason)
}

func (c Config) rowsOf(ctx context.Context, name, symbol string, day time.Time) ([]contracts.ReadingRecord, error) {
	if c.Read == nil {
		return nil, nil
	}
	from := contracts.Day(day.AddDate(0, 0, -lookbackDays).Format(dayLayout))
	rows, err := c.Read.WinnerReadings(ctx, name, "underlying", symbol, from, contracts.Day(day.Format(dayLayout)))
	if err != nil {
		return nil, fmt.Errorf("home_companies: %s of %s: %w", name, symbol, err)
	}
	return rows, nil
}

func newestOK(rows []contracts.ReadingRecord) *reading {
	for _, r := range slices.Backward(rows) {
		if r.State != "ok" || r.Value == nil {
			continue
		}
		return &reading{value: *r.Value, day: r.Day.Time}
	}
	return nil
}

// ivpOf is the newest ok market.ivp_ibkr reading, else a gap that carries the reason of the stored row.
func (c Config) ivpOf(ctx context.Context, symbol string, day time.Time) (*reading, gap, error) {
	rows, err := c.rowsOf(ctx, ivpName, symbol, day)
	if err != nil {
		return nil, gap{}, err
	}
	if rd := newestOK(rows); rd != nil {
		rd.source = ibkrSource
		return rd, gap{}, nil
	}
	return nil, ivpGapOf(rows), nil
}

// ivpGapOf names why the IBKR IVP is not ok from its newest stored row.
func ivpGapOf(own []contracts.ReadingRecord) gap {
	const label = "IV percentile: "
	if len(own) == 0 {
		return mkGap("no_data", label+ivpNoHistoryText)
	}
	r := own[len(own)-1]
	code := 0
	if r.ReasonCode != nil {
		code = *r.ReasonCode
	}
	switch code {
	case 1:
		return mkGap("missing_input", label+ivpNoInputText)
	case 2:
		n := 0
		for _, p := range r.Parameters {
			if p.Param == "observations" && p.ValueNum != nil {
				n = int(*p.ValueNum)
			}
		}
		return mkGap("missing_input", label+fmt.Sprintf(ivpShortText, n))
	case 3:
		return mkGap("stale_input", label+ivpStaleText)
	case 5:
		return mkGap("missing_input", label+ivpBadText)
	}
	return mkGap("missing_input", label+fmt.Sprintf(ivpOtherText, code))
}

// zone is the zone of cfg when generatedAt is +08:00 in it, else +08:00: the schema fixes the offset.
func (c Config) zone(t time.Time) *time.Location {
	if c.Zone == nil {
		return zoneOwner
	}
	if _, off := t.In(c.Zone).Zone(); off != 8*3600 {
		return zoneOwner
	}
	return c.Zone
}

func currencyOf(market string) (string, bool) {
	switch strings.ToUpper(market) {
	case "US":
		return "USD", true
	case "JP":
		return "JPY", true
	}
	return "", false
}

func mkGap(reason, text string) gap { return gap{Kind: "gap", Reason: reason, Text: clip(text)} }

// clip cuts text to the schema limit on a rune boundary.
func clip(s string) string {
	if utf8.RuneCountInString(s) <= maxText {
		return s
	}
	return string([]rune(s)[:maxText])
}

// priceCell is the price line: the buy band reading with the hand price, or the gap that says why not.
func (c Config) priceCell(band *reading, reason, hand string, day time.Time) (any, bool) {
	switch {
	case c.Read == nil:
		return mkGap("no_reader", noReaderText+hand), false
	case band == nil:
		return mkGap("no_data", bandGapText(reason)+hand), false
	}
	bandValue, err := decimal.NewFromString(band.value)
	if err != nil {
		return mkGap("no_data", bandNotNumber+hand), false
	}
	shown := bandValue.String()
	text := shown + hand
	if band.day.Before(day) {
		text = shown + " · " + band.day.Format("01-02") + hand
	}
	return figure{Kind: "value", Value: json.Number(shown), Text: clip(text), Unit: "price"}, true
}
