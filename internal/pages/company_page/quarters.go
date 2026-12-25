package company_page

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
)

const (
	shownQuarters = 6
	// the days between a quarter end and the same quarter a year before; a 53 week year is 371.
	minYearDays, maxYearDays = 350, 380
)

// yearAgo is the quarter that ends one year before the newest.
func (c *company) yearAgo() (companydataapi.Quarter, bool) {
	newest, err := time.Parse(time.DateOnly, string(c.quarters[0].PeriodEnd))
	if err != nil {
		return companydataapi.Quarter{}, false
	}
	for _, q := range c.quarters[1:] {
		end, err := time.Parse(time.DateOnly, string(q.PeriodEnd))
		if days := int(newest.Sub(end).Hours() / 24); err == nil && days >= minYearDays && days <= maxYearDays {
			return q, true
		}
	}
	return companydataapi.Quarter{}, false
}

// short writes "FY2027 Q3" as "27Q3".
func short(q companydataapi.Quarter) string {
	year, number, ok := strings.Cut(strings.TrimPrefix(q.Label, "FY"), " ")
	if !ok || len(year) != 4 {
		return label(q)
	}
	return year[2:] + number
}

func value(cell companydataapi.Cell) (decimal.Decimal, bool) {
	if cell.Missing {
		return decimal.Zero, false
	}
	return number(cell.Value)
}

func (c *company) quartersBlock() *quartersVM {
	out := &quartersVM{Title: titleQuarters, Bars: []barVM{}}
	if len(c.quarters) == 0 {
		out.Reason = c.noData
		return out
	}
	shown := slices.Clone(c.quarters[:min(len(c.quarters), shownQuarters)])
	slices.Reverse(shown) // oldest at the left
	tallest := decimal.Zero
	for _, q := range shown {
		for _, cell := range []companydataapi.Cell{q.Revenue, q.NetIncome} {
			if d, ok := value(cell); ok {
				tallest = decimal.Max(tallest, d)
			}
		}
	}
	bar := func(cell companydataapi.Cell) (text, height string) {
		d, ok := value(cell)
		if !ok {
			return textNoFigure, "0"
		}
		height = "0"
		if tallest.IsPositive() && d.IsPositive() {
			height = d.Mul(hundred).Div(tallest).StringFixed(1)
		}
		return hundredMillions(d), height
	}
	for i, q := range shown {
		b := barVM{Label: short(q), Latest: i == len(shown)-1}
		b.RevenueText, b.RevenueHeight = bar(q.Revenue)
		b.IncomeText, b.IncomeHeight = bar(q.NetIncome)
		out.Bars = append(out.Bars, b)
	}
	out.Sentence = c.trend()
	out.Footnote = fmt.Sprintf(fmtQuartersFootnote, c.currencyName())
	out.Link = &linkVM{Label: textMoreQuarters, Path: "/company-quarters?c=" + url.QueryEscape(c.row.Key)}
	return out
}

// trend compares the newest quarter with the same one a year before; the verdict needs both figures.
func (c *company) trend() string {
	newest := c.quarters[0]
	old, hasOld := c.yearAgo()
	ups, downs := 0, 0
	part := func(format string, now, before companydataapi.Cell, named ...any) string {
		n, ok := value(now)
		if !ok {
			return fmt.Sprintf(format, append(named, textNoFigure)...)
		}
		out := fmt.Sprintf(format, append(named, c.amount(now.Value))...)
		b, ok := value(before)
		if !hasOld || !ok || !b.IsPositive() {
			return out + textNoYearAgo
		}
		change, versus := n.Sub(b).Div(b), fmtVersusUp
		if change.IsNegative() {
			versus = fmtVersusDown
			downs++
		} else if change.IsPositive() {
			ups++
		}
		return out + fmt.Sprintf(versus, label(old), percent(change))
	}
	text := part(fmtLatestRevenue, newest.Revenue, old.Revenue, label(newest)) + clauseJoint +
		part(fmtLatestIncome, newest.NetIncome, old.NetIncome) + fullStop
	switch {
	case ups == 2:
		return textBetter + text
	case downs == 2:
		return textWorse + text
	case ups == 1 && downs == 1:
		return textMixed + text
	}
	return text
}
