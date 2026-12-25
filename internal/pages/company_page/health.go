package company_page

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/andrewrong/optdesk/internal/compute/companydataapi"
	"github.com/andrewrong/optdesk/internal/compute/companyhealthapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	seriesTreasury = "DGS10"
	treasuryWindow = 14 // days back the newest yield is looked for
)

// treasury is the newest stored 10 year yield as a decimal fraction (the series is in percent) and its day.
func (c *company) treasury(ctx context.Context) (string, contracts.Day) {
	if c.in.Series == nil {
		return "", ""
	}
	points, err := c.in.Series.SeriesPoints(ctx, seriesTreasury, daysBefore(c.in.Today, treasuryWindow), c.in.Today)
	if err != nil {
		return "", ""
	}
	var value string
	var day contracts.Day
	for _, p := range points {
		d := contracts.Day(p.ObservationDate.Format(time.DateOnly))
		if p.Value != nil && d >= day {
			value, day = decimal.NewFromFloat(*p.Value).Shift(-2).String(), d
		}
	}
	return value, day
}

// balances are the USD instant facts of one concept, the newest filing of each period end.
func balances(facts []contracts.FundamentalFact, concept string) []companyhealthapi.Balance {
	newest := map[contracts.Day]contracts.FundamentalFact{}
	for _, f := range facts {
		if f.Concept != concept || f.Unit != "USD" || f.PeriodStart != nil {
			continue
		}
		end := contracts.Day(f.PeriodEnd.Format(time.DateOnly))
		if old, ok := newest[end]; !ok || f.Filed.After(old.Filed.Time) {
			newest[end] = f
		}
	}
	out := []companyhealthapi.Balance{}
	for end, f := range newest {
		out = append(out, companyhealthapi.Balance{PeriodEnd: end, Value: f.Value})
	}
	return out
}

func (c *company) health(ctx context.Context) *healthVM {
	out := &healthVM{Title: titleHealth, Aspects: []aspectVM{}}
	if len(c.quarters) == 0 {
		out.Reason = c.noData
		return out
	}
	in := companyhealthapi.Input{
		Quarters: c.quarters, Equity: balances(c.facts, "StockholdersEquity"), Assets: balances(c.facts, "Assets"),
		Price: c.close, SIC: c.sic(),
	}
	if c.resolved != nil {
		in.FairTop = c.resolved.Lines.FairHigh
	}
	in.TreasuryYield, _ = c.treasury(ctx)
	in.NeutralValue = c.cash.Neutral.Value
	res := c.in.Health(in)
	for _, a := range res.Aspects {
		out.Aspects = append(out.Aspects, c.aspect(a))
	}
	out.Sentence, out.Footnote = overall(res), textHealthFootnote
	return out
}

func overall(res companyhealthapi.Result) string {
	var passed, judged int
	var good []string
	weak := ""
	for _, a := range res.Aspects {
		passed += a.Passed
		judged += a.Judged
		switch {
		case a.Judged > 0 && a.Passed == a.Judged:
			good = append(good, aspectNames[a.Key])
		case a.Key == companyhealthapi.AspectValuation && a.Judged > 0:
			weak = fmt.Sprintf(fmtValuationWeak, a.Judged, a.Passed)
		}
	}
	if judged == 0 {
		return textNothingJudged
	}
	out := fmt.Sprintf(fmtOverall, judged, passed)
	if len(good) > 0 {
		out += fmt.Sprintf(fmtAllGood, strings.Join(good, listJoint))
	}
	return out + weak + textTapRow
}

func (c *company) aspect(a companyhealthapi.Aspect) aspectVM {
	out := aspectVM{Key: a.Key, Name: aspectNames[a.Key], Segments: []string{}, Items: []itemVM{},
		CountText: textNoCount, Summary: textNothingJudged}
	var failed []string
	labels := map[string]string{
		companyhealthapi.StatePass: labelPass, companyhealthapi.StateFail: labelFail,
		companyhealthapi.StateNoData: labelNoData, companyhealthapi.StateNotApplicable: labelNA,
	}
	for _, it := range a.Items {
		if it.State == companyhealthapi.StatePass || it.State == companyhealthapi.StateFail {
			out.Segments = append(out.Segments, it.State)
		}
		if it.State == companyhealthapi.StateFail {
			failed = append(failed, itemNames[it.Key])
		}
		out.Items = append(out.Items, itemVM{Key: it.Key, State: it.State, Label: labels[it.State], Text: c.itemText(it)})
	}
	slices.SortStableFunc(out.Segments, func(a, b string) int { return strings.Compare(b, a) }) // passes first
	if a.Judged > 0 {
		out.CountText, out.Summary = fmt.Sprintf(fmtCount, a.Passed, a.Judged), textAllPassed
		if len(failed) > 0 {
			out.Summary = fmt.Sprintf(fmtFailed, strings.Join(failed, listJoint))
		}
	}
	return out
}

func (c *company) itemText(it companyhealthapi.Item) string {
	name := itemNames[it.Key]
	switch it.State {
	case companyhealthapi.StateNoData:
		if it.Key == companyhealthapi.ItemCurrentRatio {
			return textNotStored
		}
		missing, ok := missingNames[it.Reason]
		if !ok {
			missing = textNoFigure
		}
		return fmt.Sprintf(fmtNoData, name, missing)
	case companyhealthapi.StateNotApplicable:
		if it.Reason == "never_paid_dividend" {
			return fmt.Sprintf(fmtNeverPaid, name)
		}
		return fmt.Sprintf(fmtFinancial, name)
	}
	return c.judgedText(it)
}

// figure is the first figure of that name the item read.
func figure(it companyhealthapi.Item, name string) companyhealthapi.Figure {
	for _, f := range it.Figures {
		if f.Name == name {
			return f
		}
	}
	return companyhealthapi.Figure{}
}

// span writes the period "a..b" of a sum in words.
func span(period string) string { return strings.Replace(period, "..", spanJoint, 1) }

func pick(pass bool, yes, no string) string {
	if pass {
		return yes
	}
	return no
}

// shareCount writes a share count in hundreds of millions.
func shareCount(s string) string {
	d, ok := number(s)
	if !ok {
		return textNoFigure
	}
	return fixed(d.Div(hundredM), 2) + " " + unitYi
}

func (c *company) judgedText(it companyhealthapi.Item) string {
	pass := it.State == companyhealthapi.StatePass
	against := it.Against
	price := closeText(c.close, c.row.Currency)
	first := companyhealthapi.Figure{}
	if len(it.Figures) > 0 {
		first = it.Figures[0]
	}
	switch it.Key {
	case companyhealthapi.ItemPriceFairTop:
		return fmt.Sprintf(pick(pass, fmtPriceWithin, fmtPriceOver), price, line(against.Value))
	case companyhealthapi.ItemFCFYield:
		return fmt.Sprintf(pick(pass, fmtYieldPass, fmtYieldFail), percentText(it.Value),
			span(figure(it, "free_cash").Period), percentText(against.Value))
	case companyhealthapi.ItemNeutralValue:
		return fmt.Sprintf(pick(pass, fmtNeutralPass, fmtNeutralFail), line(it.Value), price)
	case companyhealthapi.ItemRevenueGrowth:
		return growthText(it, whatRevenue, pass)
	case companyhealthapi.ItemNetIncomeGrowth:
		return growthText(it, whatIncome, pass)
	case companyhealthapi.ItemRevenueSequential:
		var oldest companyhealthapi.Figure
		if len(it.Figures) > 0 {
			oldest = it.Figures[len(it.Figures)-1]
		}
		return fmt.Sprintf(pick(pass, fmtSeqPass, fmtSeqFail), oldest.Period, first.Period)
	case companyhealthapi.ItemRevenueAccelerates:
		return fmt.Sprintf(pick(pass, fmtAccelPass, fmtAccelFail), percentText(it.Value), first.Period,
			against.Period, percentText(against.Value))
	case companyhealthapi.ItemOperatingMargin:
		return fmt.Sprintf(fmtMargin, percentText(it.Value), first.Period, against.Period, percentText(against.Value))
	case companyhealthapi.ItemReturnOnEquity:
		return fmt.Sprintf(pick(pass, fmtROEPass, fmtROEFail), percentText(it.Value),
			span(figure(it, "net_income").Period), percentText(against.Value))
	case companyhealthapi.ItemCashConversion:
		return fmt.Sprintf(pick(pass, fmtConvPass, fmtConvFail), c.amount(it.Value), c.amount(against.Value), span(against.Period))
	case companyhealthapi.ItemFCFDebt:
		return fmt.Sprintf(fmtFCFDebt, c.amount(it.Value), span(figure(it, "free_cash").Period),
			c.amount(against.Value), against.Period)
	case companyhealthapi.ItemLiabilities:
		return fmt.Sprintf(pick(pass, fmtLiabPass, fmtLiabFail), percentText(it.Value),
			figure(it, "total_assets").Period, percentText(against.Value))
	case companyhealthapi.ItemCashDebt:
		return fmt.Sprintf(pick(pass, fmtCashDebtPass, fmtCashDebtFail), c.amount(it.Value), c.amount(against.Value), against.Period)
	case companyhealthapi.ItemPayoutCovered:
		return fmt.Sprintf(pick(pass, fmtPayoutPass, fmtPayoutFail), c.amount(against.Value), c.amount(it.Value), span(against.Period))
	case companyhealthapi.ItemSharesDown:
		return fmt.Sprintf(fmtShares, shareCount(it.Value), figure(it, sharesFigure).Period,
			against.Period, shareCount(against.Value))
	case companyhealthapi.ItemDividendKept:
		return fmt.Sprintf(fmtDividend, c.amount(it.Value), figure(it, "dividends").Period, against.Period, c.amount(against.Value))
	}
	return itemNames[it.Key]
}

// sharesFigure is the name companyhealth gives the diluted share figure.
const sharesFigure = "shares_diluted"

// growthText is a year on year item: its figures are the newest quarter and the same one a year ago.
func growthText(it companyhealthapi.Item, what string, pass bool) string {
	var now, old companyhealthapi.Figure
	if len(it.Figures) > 1 {
		now, old = it.Figures[0], it.Figures[1]
	}
	format := fmtGrowthUp
	if v, ok := number(it.Value); ok && v.IsNegative() {
		format = fmtGrowthDown
	}
	change, _ := number(it.Value)
	return fmt.Sprintf(format, what, percent(change), now.Period, old.Period, pick(pass, textOver, textNot),
		percentText(it.Against.Value))
}

// label names a quarter; its period end when it has no fiscal label.
func label(q companydataapi.Quarter) string {
	if q.Label == "" {
		return string(q.PeriodEnd)
	}
	return q.Label
}
