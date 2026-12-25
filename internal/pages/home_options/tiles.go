package home_options

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/pages/shared"
)

// The tiles and the series place the figures of optionresult.OptionIncomeDefinition: the count, the dollar sign,
// the thousands separators and the captions. Nothing is added, divided or converted here.
const (
	reasonNoData   = "no_data"
	reasonCurrency = "unsupported_currency"
	reasonQuote    = "missing_quote"

	captionSep     = "; "
	maxNoteRunes   = 200
	unitStructures = "structures" // the schema's unit word; the count is of opening batches (see the captions)
)

// clip cuts s to the schema's limit of a note.
func clip(s string) string {
	if r := []rune(s); len(r) > maxNoteRunes {
		return string(r[:maxNoteRunes-1]) + "…"
	}
	return s
}

// countFigure is the CountFigure of the schema.
type countFigure struct {
	Kind  string `json:"kind"`
	Value int    `json:"value"`
	Text  string `json:"text"`
	Unit  string `json:"unit"`
}

// usdFigure is the unsigned UsdFigure of the schema.
type usdFigure struct {
	Kind  string      `json:"kind"`
	Value json.Number `json:"value"`
	Text  string      `json:"text"`
	Unit  string      `json:"unit"`
}

// place sets the four tiles, the series, the notes, the gaps and the say of the card from the figures.
func place(k *card, c Config, f figures, asOf string, rp replayed, d time.Time) {
	inc := f.income
	month, ytd := inc.Windows[0], inc.Windows[1]
	base := asOf + ", " + scopeWords(rp.aliases)
	k.Notes = append(k.Notes, noteDefinition+blockapi.IncomeBasis, noteFx(inc, f.pairs, c.Zone))
	k.Notes = slices.DeleteFunc(k.Notes, func(n string) bool { return n == "" })
	if len(rp.aliases) > 1 {
		k.Notes = append(k.Notes, noteMerged)
	}
	k.Gaps = append(k.Gaps, gapsOf(inc, f.pairs)...)
	if note := shared.ClosedNote(rp.closed); note != "" {
		k.Notes = append(k.Notes, clip(note))
	}

	k.Tiles.Sold = tile{
		Label:   labelSold,
		Figure:  countFigure{Kind: "value", Value: month.SoldBatches, Text: fmt.Sprint(month.SoldBatches), Unit: unitStructures},
		Caption: base + captionSep + fmt.Sprintf(textSoldYtd, month.SoldBatches, ytd.SoldBatches),
	}
	k.Tiles.PremiumMon = closedTile(ytd, month, base)
	k.Tiles.OpenPremium = openTile(f.open, base)
	k.Tiles.MaxLoss = lossTile(f, base)
	k.Say, k.Series = sayNoSold, series(d, inc)
	if f.income.Windows[1].KeptShare != "" || ytd.ClosedPremium != "0.0000" {
		if fig, ok := k.Tiles.PremiumMon.Figure.(figure); ok {
			k.Say = sayPremium + fig.Text + sayPremiumEnd
		}
	}
	if hasFigure(k.Series) {
		k.Gaps = slices.DeleteFunc(k.Gaps, func(g gap) bool { return g.Text == textMonthly })
	}
	if rp.review > 0 {
		k.Gaps = append(k.Gaps, noData(fmt.Sprintf(textReview, rp.review)))
	}
}

// closedTile is the sold premium of the pieces closed this year (opening premium net of commissions), with the
// realized result and the kept share of the same pieces in its caption.
func closedTile(ytd, month blockapi.IncomeWindow, base string) tile {
	t := tile{Label: labelClosed, Figure: noData(textNoSold)}
	if ytd.ClosedPieces == 0 {
		t.Caption = base + captionSep + textNoSold
		return t
	}
	t.Figure = money(roundCents(ytd.ClosedPremium))
	parts := []string{base, captionYtd}
	if r, ok := money(roundCents(ytd.Realized)).(figure); ok {
		parts = append(parts, captionReal+r.Text)
	}
	if ytd.KeptShare != "" {
		parts = append(parts, captionKept+keptText(ytd.KeptShare))
	}
	if r, ok := money(roundCents(month.Realized)).(figure); ok && month.ClosedPieces > 0 {
		parts = append(parts, captionMonthReal+r.Text)
	}
	t.Caption = strings.Join(parts, captionSep)
	return t
}

// keptText is the kept share as a percent with one place, half away from zero.
func keptText(share string) string {
	k, err := decimal.NewFromString(share)
	if err != nil {
		return textNoFigure
	}
	pct := k.Mul(decimal.NewFromInt(100)).Round(1)
	text := pct.Abs().StringFixed(1) + "%"
	if pct.IsNegative() {
		text = minus + text
	}
	return text
}

func openTile(inc blockapi.Income, base string) tile {
	t := tile{Label: labelOpen}
	switch {
	case inc.OpenPieces == 0 && hasOpenGap(inc):
		t.Figure = gap{Kind: "gap", Reason: reasonQuote, Text: textFxGap}
		t.Caption = base
	case inc.OpenPieces == 0:
		t.Figure = usd2(inc.OpenPremium)
		t.Caption = base + captionSep + textNoOpen
	case strings.HasPrefix(inc.OpenPremium, "-"):
		t.Figure = noData(textNetPaid)
		t.Caption = base
	default:
		t.Figure = usd2(inc.OpenPremium)
		t.Caption = base + captionSep + textRemaining
	}
	if n := openGapCount(inc); n > 0 {
		t.Caption += captionSep + fmt.Sprintf(textNotConverted, n)
	}
	return t
}

func lossTile(f figures, base string) tile {
	t := tile{Label: labelMaxLoss, Figure: noData(textMaxLoss)}
	if !f.lossOn {
		return t
	}
	o := f.loss
	t.Caption = base
	if o.OpenCount == 0 {
		t.Caption += captionSep + textNoOpen
	}
	if o.MaxLossGap == "" && o.Unnumbered > 0 {
		t.Caption += captionSep + fmt.Sprintf(textAtLeast, o.Unnumbered)
	}
	if o.Covered > 0 {
		t.Caption += captionSep + fmt.Sprintf(textCoveredNotCounted, o.Covered)
	}
	if o.OtherCurrency > 0 && o.MaxLossGap == "" {
		t.Caption += captionSep + fmt.Sprintf(textNotConverted, o.OtherCurrency)
	}
	if o.Unreadable > 0 {
		t.Caption += captionSep + fmt.Sprintf(textUnreadable, o.Unreadable)
	}
	switch {
	case o.MaxLossGap == reasonCurrency:
		t.Figure = gap{Kind: "gap", Reason: reasonQuote, Text: fmt.Sprintf(textNoFactor, o.OtherCurrency)}
	case o.MaxLossGap != "" && o.Uncovered > 0:
		t.Figure = noData(fmt.Sprintf(textUncovered, o.Uncovered, usdText(o.MaxLossUsd.Value)))
	case o.MaxLossGap != "":
		t.Figure = noData(textNoFigure)
	default:
		t.Figure = usd2(o.MaxLossUsd.Value)
	}
	return t
}

// hasOpenGap reports a gap of an open piece (a rate that is missing, stale or has no pair).
func hasOpenGap(inc blockapi.Income) bool { return openGapCount(inc) > 0 }

func openGapCount(inc blockapi.Income) int {
	n := 0
	for _, g := range inc.Gaps {
		if g.Reason == blockapi.GapNoPair || g.Reason == blockapi.GapNoRate || g.Reason == blockapi.GapStaleRate {
			n++
		}
	}
	return n
}

// gapsOf lists the amounts the definition left out, one line per currency and reason.
func gapsOf(inc blockapi.Income, pairs []fxpairs.Pair) []gap {
	type key struct{ ccy, reason string }
	count := map[key]int{}
	for _, g := range inc.Gaps {
		count[key{g.Currency, g.Reason}]++
	}
	keys := make([]key, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int { return strings.Compare(a.ccy+a.reason, b.ccy+b.reason) })
	out := make([]gap, 0, len(keys))
	for _, k := range keys {
		pair := k.ccy
		if p, ok := fxpairs.ForCurrency(pairs, k.ccy); ok {
			pair = p.Pair
		}
		reason, format := reasonQuote, textGapRate
		switch k.reason {
		case blockapi.GapNoPair:
			reason, format = reasonCurrency, textGapPair
		case blockapi.GapStaleRate:
			format = textGapStale
		case blockapi.GapNoFlexRate:
			format = textGapFlex
		case blockapi.GapBadFigure:
			reason, format = reasonNoData, textGapFigure
		}
		out = append(out, gap{Kind: "gap", Reason: reason, Text: fmt.Sprintf(format, pair, count[k])})
	}
	return out
}

// noteFx names the rate used for every currency converted at the latest rate, with the day and the instant it
// was quoted (in the page's zone); empty when nothing was converted.
func noteFx(inc blockapi.Income, pairs []fxpairs.Pair, zone *time.Location) string {
	ccys := make([]string, 0, len(inc.RatesUsed))
	for c := range inc.RatesUsed {
		ccys = append(ccys, c)
	}
	slices.Sort(ccys)
	parts := make([]string, 0, len(ccys))
	for _, c := range ccys {
		q := inc.RatesUsed[c]
		pair := c
		if p, ok := fxpairs.ForCurrency(pairs, c); ok {
			pair = p.Pair
		}
		parts = append(parts, fmt.Sprintf(textRateUsed, pair, q.Rate, q.QuotedAt.In(zone).Format("2006-01-02 15:04"), q.Day))
	}
	return strings.Join(parts, captionSep)
}

// seriesCaption is the caption of the month series, from the definition.
func seriesCaption(inc blockapi.Income, aliases []string) string {
	return fmt.Sprintf(captionSeries, scopeWords(aliases), blockapi.IncomeBasis)
}

// series is the six calendar months ending with the month of d, oldest first. The premium of a month is the
// ClosedPremium of the pieces the definition closed in that month, the closed figure their Realized; a month
// the definition does not list (none closed, or before this year) is a gap.
func series(d time.Time, inc blockapi.Income) []point {
	first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	out := make([]point, 0, months)
	for i := months - 1; i >= 0; i-- {
		m := first.AddDate(0, -i, 0)
		key := m.Format(monthLayout)
		var prem, closed any = noData(textNoClosed), noData(textNoClosed)
		for _, im := range inc.Months {
			if im.Month == key {
				prem, closed = money(roundCents(im.ClosedPremium)), money(roundCents(im.Realized))
				break
			}
		}
		out = append(out, point{Month: key, Label: monthLabels[m.Month()-1], Premium: prem, Closed: closed})
	}
	return out
}

// hasFigure reports whether any point of the series carries a premium figure.
func hasFigure(pts []point) bool {
	for _, p := range pts {
		if _, ok := p.Premium.(figure); ok {
			return true
		}
	}
	return false
}

// scopeWords names the aliases, sorted: scopeOne for one, scopeMany for several.
func scopeWords(aliases []string) string {
	s := slices.Sorted(slices.Values(aliases))
	switch len(s) {
	case 0:
		return scopeNone
	case 1:
		return fmt.Sprintf(scopeOne, s[0])
	}
	return fmt.Sprintf(scopeMany, strings.Join(s, scopeJoin))
}

// usd2 places one decimal text as an unsigned figure; an empty or unreadable one is zero.
func usd2(v string) usdFigure {
	d, err := decimal.NewFromString(v)
	if err != nil {
		d = decimal.Zero
	}
	r := d.Round(2).Abs()
	return usdFigure{Kind: "value", Value: json.Number(r.StringFixed(2)), Text: usdText(v), Unit: "usd"}
}

// usdText is the decimal text v as "$" with thousands grouped and two decimals, rounded half away from zero;
// a negative gets U+2212 unless it rounds to zero. An empty or unreadable text is "$0.00".
func usdText(v string) string {
	d, err := decimal.NewFromString(v)
	if err != nil {
		return "$0.00"
	}
	r := d.Round(2)
	whole, frac, _ := strings.Cut(r.Abs().StringFixed(2), ".")
	out := "$" + shared.GroupDigits(whole) + "." + frac
	if r.IsNegative() {
		out = minus + out
	}
	return out
}
