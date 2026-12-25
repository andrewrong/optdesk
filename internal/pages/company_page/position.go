package company_page

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// minBarEnd is the smallest right end of the share bars, in percent of the family net.
var minBarEnd = decimal.NewFromInt(20)

// holdingReasons are why the family's holding has no figure.
var holdingReasons = map[string]string{
	"no_reader":   textNoHoldingReader,
	"no_account":  textNoAccountData,
	"read_failed": textAccountsRead,
	"no_rate":     textNoHoldingRate,
	"no_quote":    textNoHoldingQuote,
}

// classesOf are the symbols of the share classes of row: the underlyings of the same issuer, row first.
func classesOf(rows []underlying.Row, row underlying.Row) []string {
	out := []string{row.Symbol}
	for _, r := range rows {
		if row.Issuer != "" && r.Issuer == row.Issuer && r.Kind == underlying.KindStock && !slices.Contains(out, r.Symbol) {
			out = append(out, r.Symbol)
		}
	}
	return out
}

func (c *company) readHolding(ctx context.Context) {
	if c.in.Holdings == nil {
		return
	}
	h, err := c.in.Holdings(ctx, c.classes, c.in.Today)
	if err != nil {
		h = Holding{Reason: "read_failed"}
	}
	c.holding = &h
}

// shareText writes a percent of the family net.
func shareText(percentValue decimal.Decimal) string {
	return strings.Replace(percent(percentValue.Div(hundred)), ".0%", "%", 1)
}

// holdingReason is why there is no figure of the holding, "" when there is one.
func (c *company) holdingReason() string {
	if c.holding == nil {
		return holdingReasons["no_reader"]
	}
	if c.holding.Reason != "" {
		return holdingReasons[c.holding.Reason]
	}
	return ""
}

func (c *company) positionCard() cardVM {
	card := cardVM{Key: "position", Label: cardPosition, Note: c.holdingReason()}
	if card.Note != "" {
		return card
	}
	value, ok1 := number(c.holding.Value.Value)
	share, ok2 := number(c.holding.Share.Value)
	if !ok1 || !ok2 {
		card.Note = textNoFigure
		return card
	}
	card.Value = "$" + fixed(value, 0)
	card.Note = textCardNoShares
	if q, ok := number(c.holding.Quantity); ok && !q.IsZero() {
		card.Note = fmt.Sprintf(fmtCardShares, fixed(q, 0), shareText(share))
	}
	return card
}

func (c *company) positionBlock() *positionVM {
	out := &positionVM{Title: titlePosition, Reason: c.holdingReason(), Bars: []exposureBarVM{}, Notes: []string{}}
	if c.holding == nil {
		return out
	}
	out.Notes = c.holdingNotes()
	if out.Reason != "" {
		return out
	}
	now, ok := number(c.holding.Share.Value)
	if !ok {
		out.Reason = textNoFigure
		return out
	}
	after, ok := number(c.holding.AfterShare.Value)
	if c.holding.AfterReason != "" || !ok {
		after = decimal.Zero
		out.Reason = holdingReasons[c.holding.AfterReason]
	}
	end := decimal.Max(minBarEnd, decimal.Max(now, after).Div(ten).Ceil().Mul(ten))
	width := func(d decimal.Decimal) string { return d.Div(end).Mul(hundred).StringFixed(2) }
	out.Sentence = fmt.Sprintf(fmtShareNow, shareText(now))
	out.Bars = append(out.Bars, exposureBarVM{Key: "now", Label: labelNow, Text: shareText(now), Stock: width(now)})
	out.Footnote = fmt.Sprintf(fmtBarEnd, shareText(end))
	if out.Reason != "" {
		return out
	}
	out.Bars = append(out.Bars, exposureBarVM{Key: "assigned", Label: labelAssigned, Text: shareText(after),
		Stock: width(now), Added: width(after.Sub(now))})
	out.Sentence += c.putsSentence(shareText(after))
	return out
}

// putsSentence says what the assignment of the sold puts does to the share.
func (c *company) putsSentence(after string) string {
	count := decimal.Zero
	for _, p := range c.holding.Puts {
		n, _ := number(p.Contracts)
		count = count.Add(n)
	}
	switch {
	case count.IsZero():
		return textSharesNoPut
	case len(c.holding.Puts) == 1:
		return fmt.Sprintf(fmtShareOnePut, count.String(), c.holding.Puts[0].Strike, after)
	}
	return fmt.Sprintf(fmtShareManyPuts, count.String(), after)
}

func (c *company) holdingNotes() []string {
	h, notes := c.holding, []string{}
	switch {
	case h.LeftNoRate:
		notes = append(notes, fmt.Sprintf(fmtLeftNoRate, h.Left))
	case h.Left > 0:
		notes = append(notes, fmt.Sprintf(fmtLeftOut, h.Left))
	}
	if h.Unread > 0 {
		notes = append(notes, fmt.Sprintf(fmtUnread, h.Unread))
	}
	if len(h.Closed) > 0 {
		notes = append(notes, fmt.Sprintf(fmtClosedLegs, len(h.Closed), strings.Join(h.Closed, closedLegSeparator)))
	}
	return notes
}
