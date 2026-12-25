package company_page

import (
	"fmt"
	"net/url"

	"github.com/shopspring/decimal"
)

// position is where the band puts the mark of that name, as a percentage of the axis.
func (c *company) position(name string) string {
	for _, m := range c.resolved.Band.Marks {
		if d, ok := number(m.Pos); ok && m.Name == name {
			return d.Mul(hundred).StringFixed(1)
		}
	}
	return ""
}

func (c *company) price() *priceVM {
	out := &priceVM{Title: titlePrice}
	if c.zone() == zoneNone {
		out.Reason = c.verdict()
		return out
	}
	l := c.resolved.Lines
	buyLow, buyHigh := line(l.BuyLow), line(l.BuyHigh)
	fairLow, fairHigh := line(l.FairLow), line(l.FairHigh)
	heavy, trim := line(l.Heavy), line(l.Trim)
	price := closeText(c.close, c.row.Currency)
	switch c.zone() {
	case zoneBuy:
		out.Sentence = fmt.Sprintf(fmtInBuy, buyHigh)
	case zoneBetween:
		out.Sentence = fmt.Sprintf(fmtBetween, fairLow)
	case zoneFair:
		format := fmtFairUpper
		if c.belowFairPrice() {
			format = fmtFairLower
		}
		out.Sentence = fmt.Sprintf(format, fairLow, fairHigh)
	case zoneAbove:
		out.Sentence = fmt.Sprintf(fmtAboveFair, fairHigh)
	case zoneNone: // returned above
	case zoneTrim:
		out.Sentence = fmt.Sprintf(fmtPastTrim, trim)
	}
	out.Sentence += fmt.Sprintf(fmtPlan, buyLow, buyHigh, heavy, trim)
	out.Chart = &chartVM{
		Aria: fmt.Sprintf(fmtPriceAria, price, buyLow, buyHigh, fairLow, fairHigh),
		Zones: []zoneVM{
			{Key: "buy", Label: labelBuyZone, Range: buyLow + "–" + buyHigh, Left: c.position("buy_low"), Right: c.position("buy_high")},
			{Key: "fair", Label: labelFair, Range: fairLow + "–" + fairHigh, Left: c.position("fair_low"), Right: c.position("fair_high")},
			{Key: "trim", Label: labelTrim, Range: fmt.Sprintf(fmtAbove, trim), Left: c.position("trim"), Right: decimal.NewFromInt(100).StringFixed(1)},
		},
		Heavy: markVM{Label: fmt.Sprintf(fmtHeavyMark, heavy), Left: c.position("heavy")},
		Close: markVM{Label: fmt.Sprintf(fmtCloseMark, price), Left: c.position("close")},
	}
	v, _ := number(c.review.V)
	out.Footnote = fmt.Sprintf(fmtFootnote, c.date(c.review.VersionDate), line(v.String()), c.currencyName())
	if c.filed != "" {
		out.Footnote += fmt.Sprintf(fmtLatest, c.date(c.filed))
	}
	out.Link = &linkVM{Label: textRevalue, Path: "/valuation-form?company=" + url.QueryEscape(c.row.Key)}
	return out
}

func (c *company) belowFairPrice() bool {
	price, ok1 := number(c.close)
	fair, ok2 := number(c.resolved.Lines.C)
	return ok1 && ok2 && price.LessThan(fair)
}
