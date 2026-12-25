package company_page

import (
	"fmt"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/cashvalueapi"
)

// barRoom leaves the longest bar short of the full width.
var barRoom = decimal.RequireFromString("1.1")

func (c *company) cashBlock() *cashVM {
	out := &cashVM{Title: titleCash, Rows: []cashRowVM{}}
	switch {
	case len(c.quarters) == 0:
		out.Reason = c.noData
		return out
	case c.close == "":
		out.Reason = textNoClose
		return out
	case c.cash.State != cashvalueapi.StateOK:
		why, ok := cashReasons[c.cash.Reason]
		if !ok {
			why = textCashUnexplained
		}
		out.Reason = fmt.Sprintf(fmtCashNoValue, why)
		return out
	}
	r := c.cash
	type bar struct{ key, name, note, value string }
	tier := func(key, name string, t cashvalueapi.Tier) bar {
		return bar{key, name, fmt.Sprintf(fmtFirstYear, trimmedPercent(t.Growth)), t.Value}
	}
	bars := []bar{tier("conservative", nameConservative, r.Conservative), tier("neutral", nameNeutral, r.Neutral),
		tier("optimistic", nameOptimistic, r.Optimistic)}
	fair := ""
	if c.resolved != nil {
		fair = c.resolved.Lines.C
		bars = append(bars, bar{"fair", nameYourFair, fmt.Sprintf(fmtSetOn, c.date(c.review.VersionDate)), fair})
	}
	bars = append(bars, bar{"close", nameNow, c.date(c.closeDay), c.close})
	longest := decimal.Zero
	for _, b := range bars {
		if d, ok := number(b.value); ok {
			longest = decimal.Max(longest, d)
		}
	}
	for _, b := range bars {
		width := "0"
		if d, ok := number(b.value); ok && longest.IsPositive() {
			width = d.Mul(hundred).Div(longest.Mul(barRoom)).StringFixed(1)
		}
		out.Rows = append(out.Rows, cashRowVM{Key: b.key, Name: b.name, Note: b.note, Value: line(b.value), Width: width})
	}
	out.Sentence = c.cashSentence(fair)
	out.Footnote, out.Note = c.cashMethod(), textCashNoteOnly
	return out
}

func (c *company) cashSentence(fairText string) string {
	neutral, ok := number(c.cash.Neutral.Value)
	if !ok {
		return ""
	}
	out := fmt.Sprintf(fmtCashNeutral, line(c.cash.Neutral.Value)) + textNoFairToSet
	if fair, ok := number(fairText); ok && fair.IsPositive() {
		diff := neutral.Sub(fair).Div(fair)
		format := fmtCashAbove
		if diff.IsNegative() {
			format = fmtCashBelow
		}
		out = fmt.Sprintf(format, line(c.cash.Neutral.Value), line(fairText), percent(diff))
		if diff.Abs().GreaterThan(reviewSpread) {
			out += textReviewAdvice
		}
	}
	price := line(c.close)
	switch c.cash.ImpliedState {
	case cashvalueapi.StateAbove:
		out += fmt.Sprintf(fmtImpliedAbove, price, percentText(c.in.CashParams.SearchHigh))
	case cashvalueapi.StateBelow:
		out += fmt.Sprintf(fmtImpliedBelow, price, percentText(c.in.CashParams.SearchLow))
	case cashvalueapi.StateOK:
		out += fmt.Sprintf(fmtImplied, price, percentText(c.cash.ImpliedGrowth))
	}
	return out
}

// points writes a fraction as percentage points without the sign.
func points(s string) string {
	d, _ := number(s)
	return d.Mul(hundred).String()
}

func (c *company) cashMethod() string {
	p, r := c.in.CashParams, c.cash
	var from, to string
	if n := len(r.Quarters); n > 0 {
		from, to = r.Quarters[n-1], r.Quarters[0]
	}
	return fmt.Sprintf(fmtCashMethod+fmtCashAssumption, c.amount(r.FreeCash), from, to, p.Years, trimmedPercent(p.TerminalGrowth),
		trimmedPercent(p.DiscountRate), trimmedPercent(p.NeutralMin), trimmedPercent(p.NeutralMax), points(p.LowStep),
		points(p.HighStep), trimmedPercent(p.LowerRate), trimmedPercent(p.HigherRate),
		line(r.NeutralAtLowerRate), line(r.NeutralAtHigherRate))
}
