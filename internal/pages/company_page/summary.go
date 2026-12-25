package company_page

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/pepbapi"
)

// zone is where the close lies against the lines of the valuation.
type zone int

const (
	zoneNone zone = iota
	zoneBuy
	zoneBetween
	zoneFair
	zoneAbove
	zoneTrim
)

var zoneWords = map[zone]struct{ tag, tone, head string }{
	zoneBuy:     {tagBuy, "good", headBuy},
	zoneBetween: {tagBetween, "info", headBetween},
	zoneFair:    {tagFair, "info", headFair},
	zoneAbove:   {tagAbove, "warn", headAbove},
	zoneTrim:    {tagTrim, "bad", headTrim},
}

// zone reads the flags the calculator set; only "between" and "above fair" need the fair line.
func (c *company) zone() zone {
	if c.resolved == nil || c.resolved.Lines.Flags == nil {
		return zoneNone
	}
	f := c.resolved.Lines.Flags
	switch {
	case f.InBuy:
		return zoneBuy
	case f.AtTrim:
		return zoneTrim
	case f.InFair:
		return zoneFair
	}
	price, ok1 := number(c.close)
	low, ok2 := number(c.resolved.Lines.FairLow)
	if ok1 && ok2 && price.LessThan(low) {
		return zoneBetween
	}
	return zoneAbove
}

// verdict is why no zone can be named.
func (c *company) verdict() string {
	switch {
	case c.review == nil:
		return textNoValuation
	case c.linesBad || c.resolved == nil:
		return textLinesFailed
	case c.close == "":
		return textNoCloseVerdict
	}
	return textNoZone
}

// distance is how far the close is above or below the top of the buy zone, as a fraction.
func (c *company) distance() (gap decimal.Decimal, below, ok bool) {
	if c.zone() == zoneNone {
		return decimal.Zero, false, false
	}
	price, ok1 := number(c.close)
	top, ok2 := number(c.resolved.Lines.BuyHigh)
	if !ok1 || !ok2 || !price.IsPositive() || !top.IsPositive() {
		return decimal.Zero, false, false
	}
	if price.LessThanOrEqual(top) {
		return top.Sub(price).Div(top), true, true
	}
	return price.Sub(top).Div(price), false, true
}

func (c *company) header() *headerVM {
	h := &headerVM{Title: title(c.row), PriceText: textNoClose}
	if c.close != "" {
		h.PriceText = fmt.Sprintf(fmtHeaderPrice, closeText(c.close, c.row.Currency), c.currencyName(), c.date(c.closeDay))
	}
	return h
}

func (c *company) summary() *summaryVM {
	out := &summaryVM{Tags: []tagVM{}, Sentence: c.verdict()}
	z := c.zone()
	if w, ok := zoneWords[z]; ok {
		out.Tags = append(out.Tags, tagVM{w.tag, w.tone})
		out.Sentence = w.head
		if gap, below, ok := c.distance(); ok && below {
			out.Sentence += fmt.Sprintf(fmtBelowTop, line(c.resolved.Lines.BuyHigh), wholePercent(gap))
		} else if ok {
			out.Sentence += fmt.Sprintf(fmtStillGap, wholePercent(gap), line(c.resolved.Lines.BuyHigh))
		}
	}
	if c.review == nil {
		out.Tags = append(out.Tags, tagVM{tagNoValuation, "warn"})
	}
	if c.stale() {
		out.Tags = append(out.Tags, tagVM{tagStale, "warn"})
		out.Sentence += fmt.Sprintf(fmtStale, c.date(c.filed), c.date(c.review.VersionDate))
	}
	out.Cards = []cardVM{c.distanceCard(), {Key: "position", Label: cardPosition, Note: textNoPosition}, c.peCard()}
	return out
}

func (c *company) distanceCard() cardVM {
	card := cardVM{Key: "distance", Label: cardDistance, Note: c.verdict()}
	gap, below, ok := c.distance()
	if !ok {
		return card
	}
	card.Value = fmt.Sprintf(fmtStillShort, wholePercent(gap))
	if below {
		card.Value = fmt.Sprintf(fmtAlreadyBelow, wholePercent(gap))
	}
	l := c.resolved.Lines
	card.Note = fmt.Sprintf(fmtCardBuyNote, closeText(c.close, c.row.Currency), line(l.BuyLow), line(l.BuyHigh))
	return card
}

// peCard is the P/E of the pepb calculator, as the companies page forms it.
func (c *company) peCard() cardVM {
	card := cardVM{Key: "pe", Label: cardPE, Note: c.noData}
	if len(c.facts) == 0 {
		return card
	}
	r := c.in.PE(pepbapi.Input{Facts: c.facts, Bars: c.bars, Today: c.in.Today}).PE
	if r.State != pepbapi.StateOK {
		card.Note = peReasons[r.Reason]
		if card.Note == "" {
			card.Note = textNoFigure
		}
		return card
	}
	card.Value = fmt.Sprintf(fmtTimes, r.Ratio)
	day := c.date(r.Day)
	switch r.PercentileReason {
	case "report_stale":
		card.Note = fmt.Sprintf(fmtPEStalePrefix, c.date(r.BasisEnd), day)
	default:
		card.Note = fmt.Sprintf(fmtPEBasis, c.date(r.BasisEnd), day)
		if sum, from, to, ok := c.yearIncome(); ok && c.quarters[0].PeriodEnd == r.BasisEnd {
			card.Note = fmt.Sprintf(fmtPENote, c.amount(sum.String()), from, to, day)
		}
	}
	return card
}

// yearIncome is the net income of the newest four quarters and their first and last labels.
func (c *company) yearIncome() (sum decimal.Decimal, from, to string, ok bool) {
	if len(c.quarters) < 4 {
		return sum, "", "", false
	}
	for _, q := range c.quarters[:4] {
		v, ok := number(q.NetIncome.Value)
		if q.NetIncome.Missing || !ok {
			return sum, "", "", false
		}
		sum = sum.Add(v)
	}
	return sum, label(c.quarters[3]), label(c.quarters[0]), true
}
