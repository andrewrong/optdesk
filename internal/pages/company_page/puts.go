package company_page

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// maxPuts is how many contracts the block lists.
const maxPuts = 3

// moneySigns are written before the money of one contract; another currency has its code.
var moneySigns = map[string]string{"USD": "$", "JPY": "¥"}

type putRead struct {
	PutsRead
	reason string
}

func (c *company) readPuts(ctx context.Context) {
	if c.in.Puts == nil {
		c.puts = putRead{reason: textPutsNoReader}
		return
	}
	r, err := c.in.Puts(ctx, c.classes, c.row.Currency, c.in.Today)
	switch {
	case err != nil:
		c.puts = putRead{reason: textPutsRead}
	case r.Total == 0:
		c.puts = putRead{reason: textPutsNone}
	case len(r.Fits) == 0:
		c.puts = putRead{PutsRead: r, reason: fmt.Sprintf(fmtPutsNoneFit, r.Total)}
	default:
		c.puts = putRead{PutsRead: r}
	}
}

// buyTop is the upper edge of the buy zone; ok is false without one.
func (c *company) buyTop() (decimal.Decimal, bool) {
	if c.resolved == nil {
		return decimal.Zero, false
	}
	top, ok := number(c.resolved.Lines.BuyHigh)
	return top, ok && top.IsPositive()
}

func inZone(p PutContract, top decimal.Decimal) bool {
	strike, ok := number(p.Strike)
	return ok && strike.LessThanOrEqual(top)
}

// chooseFits are at most maxPuts contracts: the highest yield struck inside the buy zone first, then the highest
// yields. found is false when none is inside the zone.
func chooseFits(fits []PutContract, top decimal.Decimal, hasZone bool) (out []PutContract, found bool) {
	rest := slices.Clone(fits)
	slices.SortStableFunc(rest, func(a, b PutContract) int {
		x, _ := number(a.YieldPct)
		y, _ := number(b.YieldPct)
		return cmp.Or(y.Cmp(x), strings.Compare(a.Strike, b.Strike))
	})
	if i := slices.IndexFunc(rest, func(p PutContract) bool { return hasZone && inZone(p, top) }); i >= 0 {
		out, found = append(out, rest[i]), true
		rest = slices.Delete(rest, i, i+1)
	}
	return append(out, rest[:min(len(rest), maxPuts-len(out))]...), found
}

func (c *company) putsBlock(ctx context.Context) *putsVM {
	out := &putsVM{Title: titlePuts, Reason: c.puts.reason, Columns: []string{headContract, headPremium, headYield, headBelow, headZone}, Rows: []putRowVM{}}
	if c.puts.Path != "" {
		out.Link = &linkVM{Label: fmt.Sprintf(fmtAllPuts, c.puts.Total), Path: c.puts.Path}
	}
	if out.Reason != "" {
		return out
	}
	top, hasZone := c.buyTop()
	chosen, found := chooseFits(c.puts.Fits, top, hasZone)
	next := c.nextReport(ctx)
	crossing, reported := false, contracts.Day("")
	for _, p := range chosen {
		report := cmp.Or(p.NextEarnings, next)
		row := c.putRow(p, top, hasZone)
		if report != "" {
			reported = report
			if report <= p.Expiry {
				row.Mark, crossing = markCrossing, true
			}
		}
		out.Rows = append(out.Rows, row)
	}
	out.Sentence = putsAdvice(chosen, top, hasZone, found)
	out.Footnote = fmt.Sprintf(fmtPutsQuote, c.puts.Quote)
	switch {
	case reported == "":
		out.Footnote += textPutsNoReport
	case crossing:
		out.Footnote += fmt.Sprintf(fmtPutsCrossing, c.date(reported))
	default:
		out.Footnote += fmt.Sprintf(fmtPutsBefore, len(chosen), c.date(reported))
	}
	return out
}

func (c *company) putRow(p PutContract, top decimal.Decimal, hasZone bool) putRowVM {
	row := putRowVM{Contract: fmt.Sprintf(fmtContract, strikeText(p.Strike), expiryText(p.Expiry)), Premium: textNoFigure,
		Yield: p.Yield, Below: p.Below, Zone: textNoFigure, Tone: "none"}
	if money, ok := number(p.Premium); ok {
		places := int32(2)
		if money.Equal(money.Truncate(0)) {
			places = 0
		}
		row.Premium = cmp.Or(moneySigns[c.row.Currency], c.row.Currency+" ") + fixed(money, places)
	}
	strike, ok := number(p.Strike)
	switch {
	case !hasZone || !ok:
	case strike.LessThanOrEqual(top):
		row.Zone, row.Tone = textInZone, "good"
	default:
		row.Zone = fmt.Sprintf(fmtOverZone, percent(strike.Sub(top).Div(top)))
	}
	return row
}

// strikeText is a strike without trailing zeros.
func strikeText(s string) string {
	if d, ok := number(s); ok {
		return d.String()
	}
	return s
}

func expiryText(d contracts.Day) string {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return string(d)
	}
	return fmt.Sprintf("%d-%d", int(t.Month()), t.Day())
}

// putsAdvice says which contract takes the stock inside the buy zone and what the higher yields cost.
func putsAdvice(chosen []PutContract, top decimal.Decimal, hasZone, found bool) string {
	switch {
	case !hasZone:
		return textPutsNoZone
	case !found:
		return textPutsNoneInZone
	}
	first := chosen[0]
	out := fmt.Sprintf(fmtPutsFirst, strikeText(first.Strike), first.Yield)
	base, _ := number(first.YieldPct)
	var dearer []string
	for _, p := range chosen[1:] {
		if y, ok := number(p.YieldPct); ok && y.GreaterThan(base) && !inZone(p, top) {
			dearer = append(dearer, strikeText(p.Strike))
		}
	}
	if len(dearer) > 0 {
		out += fmt.Sprintf(fmtPutsDearer, strings.Join(dearer, textAnd))
	}
	return out
}
