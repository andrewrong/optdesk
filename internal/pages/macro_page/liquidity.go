package macro_page

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/liquidityapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/liquidity-view.md, Decisions 2, 3, 7, 9 and 11.
//
// This file reads the fourteen series of liquidityapi.Input, calls the Func it is given once and writes the
// Result as four sentences and four taps. The only arithmetic is rounding for display.

const (
	// liquidityLookbackDays is how far before day the series are read; the high-yield series is read from
	// highYieldFloor so its percentile window is whatever is stored.
	liquidityLookbackDays = 400
	highYieldFloor        = contracts.Day("2000-01-01")
	highYieldID           = "BAMLH0A0HYM2"

	// With Liquidity set the sentence is the text of Decision 4 of the design.
	// The sentences and notes are Chinese and live in zh_texts.go.
)

var liquidityIDs = []string{
	"WRESBAL", "RRPONTSYD", "WALCL", "WDTGAL", "TLAACBW027SBOG", "WLCFLPCL",
	"SOFR", "IORB", "SOFR99",
	highYieldID, "BAMLC0A0CM", "BAA10Y",
	"NFCI", "STLFSI4",
}

// gapReason maps a reason of a figure to its gap reason (Decision 11); an unknown reason is missing_input.
func gapReason(r compute.Reason) string {
	switch r {
	case compute.NoInput:
		return "no_data"
	case compute.StaleInput:
		return "stale_input"
	case liquidityapi.MissingInput, compute.ShortHistory, compute.ZeroRange, compute.BadInput:
		return "missing_input"
	default:
		return "missing_input"
	}
}

var gapWords = map[string]string{
	"no_data":       textNoDataYet,
	"missing_input": textInputMissing,
	"stale_input":   textStoredOld,
}

func gapOf(what string, r compute.Reason) gap {
	reason := gapReason(r)
	return gap{Reason: reason, Text: what + ": " + gapWords[reason]}
}

type liquidityLine struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Sentence   any    `json:"sentence"`
	SourceText string `json:"source_text"`
}

type liquidityRow struct {
	Label   string  `json:"label"`
	Text    any     `json:"text"`
	DataDay *string `json:"data_day"`
}

type liquidityTap struct {
	Key   string         `json:"key"`
	Label string         `json:"label"`
	Rows  []liquidityRow `json:"rows"`
	Note  *string        `json:"note"`
}

type liquidityBlock struct {
	BackgroundText string          `json:"background_text"`
	Lines          []liquidityLine `json:"lines"`
	Taps           []liquidityTap  `json:"taps"`
	Views          []liquidityView `json:"views,omitempty"`
}

// withLiquidity reads the series, calls c.Liquidity once and turns the page into its v2 form. An error of a
// read is an error, never a gap; a nil r reads nothing and every series is a gap.
func withLiquidity(ctx context.Context, r store.SeriesReader, c Config, d time.Time, vm *viewModel) error {
	if c.Liquidity == nil {
		return nil
	}
	in, err := liquidityInput(ctx, r, c, d)
	if err != nil {
		return err
	}
	vm.SchemaVersion = 2
	vm.LiquidityTitle = zhLiquidityTitle
	res := withH8Lag(c.Liquidity, in)
	vm.Liquidity = liquidityFrom(res)
	if c.Views != nil {
		vm.SchemaVersion = 4
		vm.LiquidityTitle = zhLiquidityTitle
		vm.Liquidity.BackgroundText = zhLiquidityBackground
		vm.Liquidity.Views = viewsOf(c.Views(ctx, r, in.Day), res.SOFR.Day)
		vm.LiquidityCard = cardFor(ctx, r, c, in.Day)
	}
	vm.Sentence = sentenceLiq
	if c.Events != nil {
		vm.Sentence = sentenceLiqEv
	}
	return nil
}

// h8MaxAgeDays is how old the bank-asset series TLAACBW027SBOG may be: H.8 is weekly and published about two weeks
// late, so a figure of the last three weeks is current.
const h8MaxAgeDays = 21

// withH8Lag computes the figures and, when the reserves-over-assets ratio is stale under the weekly age limit, takes
// that one figure again under the H.8 limit. The compute function keeps one weekly limit for every figure.
func withH8Lag(f liquidityapi.Func, in liquidityapi.Input) liquidityapi.Result {
	res := f(in)
	if res.ReservesOverAssets.Reason != compute.StaleInput || in.Params.WeeklyMaxAgeDays >= h8MaxAgeDays {
		return res
	}
	in.Params.WeeklyMaxAgeDays = h8MaxAgeDays
	res.ReservesOverAssets = f(in).ReservesOverAssets
	return res
}

func liquidityInput(ctx context.Context, r store.SeriesReader, c Config, d time.Time) (liquidityapi.Input, error) {
	day := contracts.Day(d.Format(dayLayout))
	from := contracts.Day(d.AddDate(0, 0, -liquidityLookbackDays).Format(dayLayout))
	got := make(map[string]compute.Series, len(liquidityIDs))
	for _, id := range liquidityIDs {
		f := from
		if id == highYieldID {
			f = highYieldFloor
		}
		if r == nil { // no reader: the series is empty and the block shows its gap
			continue
		}
		rows, err := r.SeriesPoints(ctx, id, f, day)
		if err != nil {
			return liquidityapi.Input{}, fmt.Errorf("macro_page: read %s: %w", id, err)
		}
		got[id] = seriesOf(rows, d)
	}
	return liquidityapi.Input{
		Day:     day,
		WRESBAL: got["WRESBAL"], RRPONTSYD: got["RRPONTSYD"], WALCL: got["WALCL"], WDTGAL: got["WDTGAL"],
		TLAACBW027SBOG: got["TLAACBW027SBOG"], WLCFLPCL: got["WLCFLPCL"],
		SOFR: got["SOFR"], IORB: got["IORB"], SOFR99: got["SOFR99"],
		BAMLH0A0HYM2: got[highYieldID], BAMLC0A0CM: got["BAMLC0A0CM"], BAA10Y: got["BAA10Y"],
		NFCI: got["NFCI"], STLFSI4: got["STLFSI4"],
		Net:    c.Net,
		Params: c.LiquidityParams,
	}, nil
}

// seriesOf keeps, per observation date, the row of the greatest RealtimeStart not after d, drops rows with no
// value or a status other than present, and returns the days ascending; nil when none is left.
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

func liquidityFrom(res liquidityapi.Result) *liquidityBlock {
	return &liquidityBlock{
		BackgroundText: zhLiquidityBackground,
		Lines: []liquidityLine{
			{"reserves", labelReserves, reservesLine(res), "FRED WRESBAL, RRPONTSYD"},
			{"money_market", labelMoneyMarket, moneyLine(res), "FRED SOFR, IORB, SOFR99"},
			{"credit", labelCredit, creditLine(res), "FRED BAMLH0A0HYM2, BAMLC0A0CM, BAA10Y"},
			{"conditions", labelConditions, conditionsLine(res), "FRED NFCI"},
		},
		Taps: []liquidityTap{
			tap("stlfsi", labelSTLFSI, noteStlfsi,
				tapRow("STLFSI4", res.STLFSI4, labelSTLFSI4, func(v float64) string { return fixed(v, 2) })),
			tap("reserves_over_assets", labelResOverAssets, "",
				tapRow(labelResOverAllAssets, res.ReservesOverAssets, labelResOverAssets, pct)),
			tap("discount_window", labelDiscountWindow, "",
				tapRow(labelPrimaryCredit, res.DiscountWindow, labelPrimaryCredit, money)),
			tap("net_liquidity", labelNetLiquidity, noteNetLiquidity, netRow(res.NetLiquidity)),
		},
	}
}

func tap(key, label, note string, rows ...liquidityRow) liquidityTap {
	t := liquidityTap{Key: key, Label: label, Rows: rows}
	if note != "" {
		t.Note = &note
	}
	return t
}

// tapRow is one tap row of a plain figure: its text and its own day, or the gap of its Reason.
func tapRow(label string, n liquidityapi.Num, what string, f func(float64) string) liquidityRow {
	if n.Reason != "" {
		return liquidityRow{Label: label, Text: gapOf(what, n.Reason)}
	}
	v, ok := parse(n.Value)
	if !ok {
		return liquidityRow{Label: label, Text: gapOf(what, liquidityapi.MissingInput)}
	}
	return liquidityRow{Label: label, Text: f(v), DataDay: dayPtr(n.Day)}
}

// netRow names the Wednesday and the RRP day it was taken with.
func netRow(n liquidityapi.Num) liquidityRow {
	const label = labelNetLiquidity
	if n.Reason != "" {
		return liquidityRow{Label: label, Text: gapOf(label, n.Reason)}
	}
	v, ok := parse(n.Value)
	if !ok {
		return liquidityRow{Label: label, Text: gapOf(label, liquidityapi.MissingInput)}
	}
	text := money(v) + textWednesday + dayText(n.Day)
	if n.Aux != "" {
		text += textRRPOf + dayText(n.Aux)
	}
	return liquidityRow{Label: label, Text: text, DataDay: dayPtr(n.Day)}
}

// firstReason is the Reason of the first figure that has one, with the name of that figure.
type named struct {
	what string
	r    compute.Reason
}

func firstGap(ns ...named) *gap {
	for _, n := range ns {
		if n.r != "" {
			g := gapOf(n.what, n.r)
			return &g
		}
	}
	return nil
}

// lineOf is the gap of the first figure with a Reason, else the text build returns; a value that is not a
// number is a missing input.
func lineOf(what string, ns []named, vals []string, build func(v []float64) string) any {
	if g := firstGap(ns...); g != nil {
		return *g
	}
	fs := make([]float64, len(vals))
	for i, s := range vals {
		v, ok := parse(s)
		if !ok {
			return gapOf(what, liquidityapi.MissingInput)
		}
		fs[i] = v
	}
	return build(fs)
}

func reservesLine(r liquidityapi.Result) any {
	ns := []named{
		{labelReserves, r.Reserves.Reason}, {labelReserves4w, r.Reserves4w.Reason},
		{labelReserves13w, r.Reserves13w.Reason}, {labelRRP, r.RRP.Reason},
	}
	vals := []string{r.Reserves.Value, r.Reserves4w.Value, r.Reserves13w.Value, r.RRP.Value}
	return lineOf(labelReserves, ns, vals, func(v []float64) string {
		return fmt.Sprintf(textReservesFmt, money(v[0]), dayText(r.Reserves.Day),
			change(v[1], weeks(r.Reserves4w.Weeks, 4)), change(v[2], weeks(r.Reserves13w.Weeks, 13)),
			money(v[3]), dayText(r.RRP.Day))
	})
}

func moneyLine(r liquidityapi.Result) any {
	ns := []named{
		{"SOFR", r.SOFR.Reason}, {labelSofrIorb, r.SofrIorbBP.Reason},
		{"IORB", r.IORB.Reason}, {labelSofr99, r.SOFR99.Reason},
	}
	vals := []string{r.SOFR.Value, r.SofrIorbBP.Value, r.IORB.Value, r.SOFR99.Value}
	return lineOf(labelMoneyMarket, ns, vals, func(v []float64) string {
		tail := fmt.Sprintf(textSofr99Fmt, fixed(v[3], 2), dayText(r.SOFR99.Day))
		if r.SofrIorbBP.Day != r.SOFR.Day || r.SofrIorbBP.Day != r.IORB.Day {
			// The spread is taken on one day on which both have a point; say so rather than pairing it with other days.
			return fmt.Sprintf(textSofrSplitFmt, fixed(v[0], 2), dayText(r.SOFR.Day), fixed(v[2], 2), dayText(r.IORB.Day),
				basis(v[1]), dayText(r.SofrIorbBP.Day)) + tail
		}
		return fmt.Sprintf(textSofrSameFmt, fixed(v[0], 2), dayText(r.SOFR.Day), basis(v[1]), fixed(v[2], 2), dayText(r.IORB.Day)) + tail
	})
}

func creditLine(r liquidityapi.Result) any {
	ns := []named{
		{labelHYSpread, r.HighYield.Reason}, {labelHYPercentile, r.HighYieldRank.Reason},
		{labelIGSpread, r.InvestmentGrade.Reason}, {labelBaa10y, r.Baa10Y.Reason},
	}
	vals := []string{r.HighYield.Value, r.HighYieldRank.Value, r.InvestmentGrade.Value, r.Baa10Y.Value}
	return lineOf(labelCredit, ns, vals, func(v []float64) string {
		return fmt.Sprintf(textCreditFmt, fixed(v[0], 2), dayText(r.HighYield.Day),
			string(r.HighYieldRank.First), r.HighYieldRank.Days, int(math.Round(v[1])),
			fixed(v[2], 2), dayText(r.InvestmentGrade.Day), fixed(v[3], 2), dayText(r.Baa10Y.Day))
	})
}

func conditionsLine(r liquidityapi.Result) any {
	return lineOf(labelNFCI, []named{{labelNFCI, r.NFCI.Reason}}, []string{r.NFCI.Value},
		func(v []float64) string {
			return fmt.Sprintf(textNFCIFmt, fixed(v[0], 2), dayText(r.NFCI.Day), zeroLineNFCI)
		})
}

func weeks(n, def int) int {
	if n > 0 {
		return n
	}
	return def
}

// change is the span with up, down or flat: four weeks up 480 yi USD, and so on.
func change(v float64, weeks int) string {
	span := fmt.Sprintf(textSpanFmt, weeks)
	yi := math.Round(v / 1e8)
	switch {
	case yi > 0:
		return span + textUp + strconv.FormatFloat(yi, 'f', 0, 64) + textYiUSD
	case yi < 0:
		return span + textDown + strconv.FormatFloat(-yi, 'f', 0, 64) + textYiUSD
	}
	return span + textFlat
}

// basis is the basis points above or below, or level.
func basis(v float64) string {
	s := fixed(math.Abs(v), 1)
	switch {
	case s == "0.0":
		return textLevelWith
	case v > 0:
		return textHigher + s + textBasisPoints
	}
	return textLower + s + textBasisPoints
}

// money is whole USD in wan yi USD from one trillion, else in yi USD.
func money(v float64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	switch {
	case v >= 1e12:
		return sign + fixed(v/1e12, 2) + textWanYiUSD
	case v >= 1e10:
		return sign + fixed(v/1e8, 0) + textYiUSD
	}
	return sign + fixed(v/1e8, 1) + textYiUSD
}

func pct(v float64) string { return fixed(v, 2) + "%" }

func fixed(v float64, places int) string { return strconv.FormatFloat(v, 'f', places, 64) }

func parse(s string) (float64, bool) {
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil && !math.IsNaN(v) && !math.IsInf(v, 0)
}

// dayText is "MM-DD" for a day text; a text that is not a day is printed as it is.
func dayText(d contracts.Day) string {
	t, err := time.Parse(dayLayout, string(d))
	if err != nil {
		return string(d)
	}
	return t.Format("01-02")
}

func dayPtr(d contracts.Day) *string {
	if d == "" {
		return nil
	}
	s := string(d)
	return &s
}
