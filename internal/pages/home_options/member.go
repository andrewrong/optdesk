// Package home_options builds the options member of the home page: a page.options_summary.v4 document read
// from the replayed option ledger (store.OptionLedgerReader replayed by a compute.OptionLedger). Every figure
// of the tiles and the six month series comes from the one definition optionresult.OptionIncomeDefinition (USD,
// opening batches, net of commissions, this month and this year to date); the max loss tile comes from the
// structures with the currency factors of that definition. This package decides no currency, no opening day
// and no direction of its own: it reads the rate rows, calls the definition and places the decimal text (sign,
// dollar sign, thousands separators). A month without a figure is the gap no_data, never zero and never a sample.
// The builder reads no clock and makes no request.
package home_options

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

const (
	dayLayout   = "2006-01-02"
	monthLayout = "2006-01"
	timeLayout  = "2006-01-02T15:04:05-07:00"
	months      = 6
	staleDays   = 4 // the freshness rule of the home members: newest trade day + 4 days at 09:30
	minus       = "−"
	usd         = "USD"

	title      = "Options overview"
	seriesText = "Closed premium"
	closedText = "Closed P/L"

	flexRateKey = "fxRateToBase"
	// fxFrom is where the daily rate rows are read from (a day before any stored rate).
	fxFrom = "2000-01-01"
)

var monthLabels = [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

var (
	idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	cents     = regexp.MustCompile(`^(-?)([0-9]+)\.([0-9]{2})00$`)
)

// Config carries the identity of the run, the owner's zone, the ledger reader, the replay function and the
// rate reader. A nil Ledger gives the no_reader page: every figure is a no_data gap. A nil Replay with a
// Ledger, and a nil Zone, are errors of Build. A nil Fx leaves every non-USD amount a gap; a nil Pairs is the
// default list of fxpairs.
type Config struct {
	RunID   string
	BuildID string
	Scope   string
	Zone    *time.Location
	Ledger  store.OptionLedgerReader
	Replay  compute.NewOptionLedgerFunc
	Fx      bar.FxRateReader
	Pairs   []fxpairs.Pair
	// Income is the one definition of the income figures (compute/optionresult.NewIncome); with a Ledger it
	// must be set.
	Income blockapi.NewOptionIncomeFunc

	// Structures and Tiles together give the max loss tile; with either nil it is the gap it was.
	Structures compute.NewOptionStructuresFunc
	Tiles      blockapi.NewOptionTilesFunc

	// StillHeld drops the legs suspected closed from the open premium and max loss tiles; nil holds every ledger leg.
	StillHeld shared.HeldFilter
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
	Tone  string      `json:"tone"`
}

type tile struct {
	Label   string `json:"label"`
	Figure  any    `json:"figure"`
	Caption string `json:"caption,omitempty"`
}

type tiles struct {
	Sold        tile `json:"sold_count_month"`
	PremiumMon  tile `json:"premium_month_usd"`
	OpenPremium tile `json:"open_premium_usd"`
	MaxLoss     tile `json:"max_loss_usd"`
}

type point struct {
	Month   string `json:"month"`
	Label   string `json:"label"`
	Premium any    `json:"premium"`
	Closed  any    `json:"closed"`
}

type stale struct {
	DataTime string `json:"data_time"`
	Text     string `json:"text"`
	IsStale  bool   `json:"is_stale"`
}

type card struct {
	Title         string   `json:"title"`
	Say           string   `json:"say"`
	Subtitle      string   `json:"subtitle"`
	Stale         stale    `json:"stale"`
	Tiles         tiles    `json:"tiles"`
	Series        []point  `json:"premium_series_6m"`
	SeriesText    string   `json:"premium_series_text"`
	ClosedText    string   `json:"closed_series_text"`
	SeriesCaption string   `json:"premium_series_caption"`
	Notes         []string `json:"notes"`
	Gaps          []gap    `json:"gaps"`
}

type sourceTime struct {
	Source   string `json:"source"`
	DataTime string `json:"data_time"`
}

type summary struct {
	Schema        string       `json:"schema"`
	SchemaVersion int          `json:"schema_version"`
	RunID         string       `json:"run_id"`
	BuildID       string       `json:"build_id"`
	Scope         string       `json:"scope"`
	Currency      string       `json:"currency"`
	GeneratedAt   string       `json:"generated_at"`
	StaleAfter    string       `json:"stale_after"`
	DataTimes     []sourceTime `json:"data_times"`
	RunStatus     string       `json:"run_status"`
	Card          card         `json:"card"`
}

// replayed is what the replay of every stored alias gave.
type replayed struct {
	positions []compute.LedgerPosition
	// held are the positions still held, closed the legs suspected closed; structures are made of held.
	held       []compute.LedgerPosition
	closed     []string
	structures []compute.Structure
	review     int
	aliases    []string
	// flexRate is the fxRateToBase of the Flex row of each position, by PositionID.
	flexRate map[string]string
}

// Build returns the page.options_summary.v4 JSON for day; at is generated_at, written in c.Zone, and the
// instant the definition reads as now. The series are the six calendar months ending with the month of day.
// An error of c.Ledger or c.Fx is an error of Build.
func Build(ctx context.Context, c Config, day contracts.Day, at time.Time) ([]byte, error) {
	if c.Zone == nil {
		return nil, errors.New("home_options: nil zone")
	}
	for name, v := range map[string]string{"run_id": c.RunID, "build_id": c.BuildID, "scope": c.Scope} {
		if !idPattern.MatchString(v) {
			return nil, fmt.Errorf("home_options: bad %s %q", name, v)
		}
	}
	d, err := time.Parse(dayLayout, string(day))
	if err != nil {
		return nil, fmt.Errorf("home_options: bad day %q: %w", day, err)
	}
	if v := reflect.ValueOf(c.Ledger); v.Kind() == reflect.Pointer && v.IsNil() {
		c.Ledger = nil // a nil pointer in the interface is a missing reader too
	}
	var rp replayed
	var in figures
	if c.Ledger != nil {
		if rp, err = replay(ctx, c, day); err != nil {
			return nil, err
		}
		if in, err = compute1(ctx, c, rp, at); err != nil {
			return nil, err
		}
	}
	return json.Marshal(assemble(c, at, d, rp, in))
}

// figures is the income of the definition and the max loss of the structures.
type figures struct {
	on     bool
	income blockapi.Income
	// open is the income of the held positions, for the open premium and max loss tiles.
	open   blockapi.Income
	loss   blockapi.OptionTilesOut
	lossOn bool
	pairs  []fxpairs.Pair
}

// compute1 reads the rates, runs the one definition and the max loss.
func compute1(ctx context.Context, c Config, rp replayed, at time.Time) (figures, error) {
	pairs := c.Pairs
	if pairs == nil {
		pairs = fxpairs.Default()
	}
	if c.Income == nil {
		return figures{}, errors.New("home_options: nil income")
	}
	book, err := readFx(ctx, c.Fx, pairs, at)
	if err != nil {
		return figures{}, err
	}
	out := figures{on: true, pairs: pairs}
	in := blockapi.IncomeInput{
		Positions: rp.positions, FlexRate: rp.flexRate, Structures: rp.structures,
		Pairs: pairs, FX: book, Now: at,
	}
	out.income = c.Income().Income(in)
	out.open = out.income
	if len(rp.closed) > 0 {
		in.Positions = rp.held
		out.open = c.Income().Income(in)
	}
	if c.Structures != nil && c.Tiles != nil {
		out.lossOn = true
		out.loss = c.Tiles().Tiles(blockapi.OptionTilesIn{Structures: rp.structures, Factor: out.open.Factors, LoneBuys: out.open.LoneBuys})
	}
	return out, nil
}

// readFx reads, of every pair of the list, the newest rate row and every daily row from fxFrom on; it decides nothing about them.
func readFx(ctx context.Context, fx bar.FxRateReader, pairs []fxpairs.Pair, at time.Time) (blockapi.FxBook, error) {
	book := blockapi.FxBook{Latest: map[string]blockapi.FxQuote{}, Daily: map[string]map[contracts.Day]string{}}
	if v := reflect.ValueOf(fx); fx == nil || (v.Kind() == reflect.Pointer && v.IsNil()) {
		return book, nil
	}
	from := contracts.Day(fxFrom)
	upTo := contracts.Day(at.UTC().AddDate(0, 0, 1).Format(dayLayout))
	for _, pr := range pairs {
		r, found, err := fx.LatestFxRate(ctx, pr.Pair, upTo)
		if err != nil {
			return book, fmt.Errorf("home_options: read fx rate %s: %w", pr.Pair, err)
		}
		if found {
			book.Latest[pr.Pair] = blockapi.FxQuote{Rate: r.Rate, Day: contracts.Day(r.RateDay.Format(dayLayout)), QuotedAt: r.QuotedAt}
		}
		rows, err := fx.FxRates(ctx, pr.Pair, from, upTo)
		if err != nil {
			return book, fmt.Errorf("home_options: read fx rows %s: %w", pr.Pair, err)
		}
		daily := map[contracts.Day]string{}
		for _, row := range rows {
			daily[contracts.Day(row.RateDay.Format(dayLayout))] = row.Rate
		}
		book.Daily[pr.Pair] = daily
	}
	return book, nil
}

// replay replays every stored alias as of day; the positions of all of them are one input of the definition.
// With Structures and Tiles set, Evaluate runs once per alias and the structures (Structures and Other of every
// alias) are returned. The Flex fxRateToBase of each trade row is kept by the position it opened.
func replay(ctx context.Context, c Config, day contracts.Day) (replayed, error) {
	rp := replayed{flexRate: map[string]string{}}
	aliases, err := c.Ledger.StoredAliases(ctx)
	if err != nil {
		return rp, fmt.Errorf("home_options: read aliases: %w", err)
	}
	rp.aliases = aliases
	for _, alias := range aliases {
		rows, err := c.Ledger.FlexTradeRows(ctx, alias)
		if err != nil {
			return rp, fmt.Errorf("home_options: read trades of %s: %w", alias, err)
		}
		if len(rows) == 0 {
			continue
		}
		if c.Replay == nil {
			return rp, errors.New("home_options: nil replay")
		}
		trades := make([]compute.LedgerTrade, 0, len(rows))
		flex := map[string]string{}
		for _, r := range rows {
			var m map[string]string
			if err := json.Unmarshal([]byte(r.Attributes), &m); err != nil {
				return rp, fmt.Errorf("home_options: attributes of %s: %w", r.TransactionID, err)
			}
			if v := m[flexRateKey]; v != "" {
				flex[alias+":"+r.TransactionID] = v
			}
			trades = append(trades, compute.LedgerTrade{TransactionID: r.TransactionID, Revision: r.Revision, Attributes: m})
		}
		res := c.Replay().Replay(compute.LedgerInput{Alias: alias, Trades: trades, AsOf: day}, compute.LedgerParams{})
		for _, p := range res.Positions {
			if v, ok := flex[batchID(p.PositionID)]; ok {
				rp.flexRate[p.PositionID] = v
			}
		}
		rp.positions = append(rp.positions, res.Positions...)
		held, closed := c.StillHeld.Apply(ctx, alias, day, res.Positions)
		rp.held = append(rp.held, held...)
		rp.closed = append(rp.closed, closed...)
		rp.review += len(res.Unresolved) + len(res.Review)
		if c.Structures != nil && c.Tiles != nil {
			sr := c.Structures().Evaluate(compute.StructureInput{
				Alias: alias, Positions: held, Cycles: res.Cycles, AsOf: day,
			}, compute.StructureParams{})
			rp.structures = append(rp.structures, sr.Structures...)
			rp.structures = append(rp.structures, sr.Other...)
		}
	}
	return rp, nil
}

// assemble builds the document. The freshness base is the newest trade day of the ledger (the latest fill,
// open or close day of the positions), never the import day.
func assemble(c Config, at, d time.Time, rp replayed, f figures) summary {
	noRows := len(rp.positions) == 0
	noText := textNoRows
	if c.Ledger == nil {
		noText = textNoReader
	}
	base, baseText := at, textNoDay
	if newest := f.income.LastTradeDay; newest != "" {
		if t, err := time.ParseInLocation(dayLayout, string(newest), c.Zone); err == nil {
			base, baseText = t, asOfText+t.Format("01-02")
		}
	}
	staleAfter := time.Date(base.Year(), base.Month(), base.Day()+staleDays, 9, 30, 0, 0, c.Zone)
	s := summary{
		Schema: "options_summary", SchemaVersion: 4,
		RunID: c.RunID, BuildID: c.BuildID, Scope: c.Scope, Currency: usd,
		GeneratedAt: at.In(c.Zone).Format(timeLayout),
		StaleAfter:  staleAfter.Format(timeLayout),
		DataTimes:   []sourceTime{},
		RunStatus:   "partial",
	}
	if !noRows {
		s.DataTimes = append(s.DataTimes, sourceTime{Source: "option_ledger", DataTime: midnight(base, c.Zone)})
	}
	k := &s.Card
	k.Title, k.Subtitle = title, subtitle
	k.SeriesText, k.ClosedText = seriesText, closedText
	k.Stale = stale{DataTime: midnight(base, c.Zone), Text: baseText, IsStale: at.After(staleAfter)}
	k.Notes = []string{}
	k.Gaps = []gap{}
	k.Series = series(d, blockapi.Income{})
	k.SeriesCaption = seriesCaption(f.income, rp.aliases)
	k.Tiles = tiles{
		Sold:        tile{Label: labelSold, Figure: noData(noText)},
		PremiumMon:  tile{Label: labelClosed, Figure: noData(noText)},
		OpenPremium: tile{Label: labelOpen, Figure: noData(noText)},
		MaxLoss:     tile{Label: labelMaxLoss, Figure: noData(textMaxLoss)},
	}
	k.Say = sayNone
	if noRows {
		k.Gaps = append(k.Gaps, noData(noText))
		return s
	}
	asOf := baseText
	if baseText == textNoDay {
		asOf = asOfText + d.Format("01-02")
	}
	place(k, c, f, asOf, rp, d)
	return s
}

func noData(text string) gap { return gap{Kind: "gap", Reason: "no_data", Text: text} }

func midnight(t time.Time, zone *time.Location) string {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, zone).Format(timeLayout)
}

// roundCents rounds a decimal text with more than two places to cents (half away from zero) and
// writes it with four places, as money reads it; any other text is returned as it is.
func roundCents(v string) string {
	if cents.MatchString(v) {
		return v
	}
	d, err := decimal.NewFromString(v)
	if err != nil {
		return v
	}
	return d.Round(2).StringFixed(4)
}

// money places the decimal text v (four places, as the definition rounds it) as a usd_signed figure. Only
// text is rearranged (the last two places are dropped when they are zero, then sign, dollar sign and
// thousands separators); an empty text, or one with a third or fourth place, is a no_data gap and is never
// rounded here.
func money(v string) any {
	if v == "" {
		return noData(textNoSold)
	}
	m := cents.FindStringSubmatch(v)
	if m == nil {
		return noData(textNotCents)
	}
	neg, digits, frac := m[1] == "-", strings.TrimLeft(m[2], "0"), m[3]
	if digits == "" {
		digits = "0"
	}
	zero := digits == "0" && frac == "00"
	if zero {
		neg = false
	}
	num := digits + "." + frac
	var groups []string
	for len(digits) > 3 {
		groups = append([]string{digits[len(digits)-3:]}, groups...)
		digits = digits[:len(digits)-3]
	}
	amount := "$" + strings.Join(append([]string{digits}, groups...), ",") + "." + frac
	tone, sign := "flat", "+"
	switch {
	case neg:
		tone, sign, num = "down", minus, "-"+num
	case !zero:
		tone = "up"
	}
	return figure{Kind: "value", Value: json.Number(num), Text: sign + amount, Unit: "usd_signed", Tone: tone}
}

// batchID is the position id without its piece suffix, the key of the Flex row that opened it.
func batchID(positionID string) string {
	if i := strings.LastIndex(positionID, ":"); i > 0 {
		return positionID[:i]
	}
	return positionID
}
