package today_page

import (
	"cmp"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// The groups of a changed company, in the order they are listed; groupNone is not listed.
const (
	groupMoved = iota
	groupStale
	groupReport
	groupNone
)

func moved(c Company) bool { return c.FiveDay != nil && math.Abs(round4(*c.FiveDay)) >= bigMove }

func reportSoon(c Company, today contracts.Day) bool {
	days, ok := daysBetween(today, c.Earnings)
	return c.Held && ok && days >= 0 && days <= reportAhead
}

func groupOf(c Company, today contracts.Day) int {
	switch {
	case moved(c):
		return groupMoved
	case c.Stale:
		return groupStale
	case reportSoon(c, today):
		return groupReport
	}
	return groupNone
}

// changedCompanies are the companies with a change, by group: moves by size, old valuations by the newest
// report, reports by date.
func changedCompanies(all []Company, today contracts.Day) []Company {
	var out []Company
	for _, c := range all {
		if groupOf(c, today) != groupNone {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b Company) int {
		g := groupOf(a, today)
		if n := cmp.Compare(g, groupOf(b, today)); n != 0 {
			return n
		}
		switch g {
		case groupMoved:
			return cmp.Compare(math.Abs(*b.FiveDay), math.Abs(*a.FiveDay))
		case groupStale:
			return cmp.Compare(b.Report, a.Report)
		}
		return cmp.Compare(a.Earnings, b.Earnings)
	})
	return out[:min(len(out), maxChanges)]
}

func changes(all []Company, today contracts.Day, reason string) changesVM {
	out := changesVM{Title: titleChanges, Reason: reason, Rows: []changeRowVM{}, Footnote: footChanges}
	if reason != "" {
		return out
	}
	list := changedCompanies(all, today)
	var count [groupNone]int
	nearest := nearestCompanies(all)
	for _, c := range list {
		count[groupOf(c, today)]++
		row := changeRowVM{Key: c.Key, Name: c.Name, Move: textNoData, Tone: "none", What: whatOf(c, today),
			Note: noteOf(c, len(nearest) > 0 && nearest[0].Key == c.Key), Path: pathCompany + url.QueryEscape(c.Key)}
		if c.FiveDay != nil {
			row.Move = signed(*c.FiveDay, 1) + "%"
			row.Tone = "up"
			if *c.FiveDay < 0 {
				row.Tone = "down"
			}
		}
		out.Rows = append(out.Rows, row)
	}
	out.Sentence = changesNone
	if len(list) > 0 {
		var parts []string
		for g, format := range []string{countMoved, countStale, countReports} {
			if count[g] > 0 {
				parts = append(parts, fmt.Sprintf(format, count[g]))
			}
		}
		out.Sentence = fmt.Sprintf(changesLead, len(list), strings.Join(parts, countSeparator))
	}
	return out
}

func whatOf(c Company, today contracts.Day) string {
	var parts []string
	if moved(c) {
		format := whatUp
		if *c.FiveDay < 0 {
			format = whatDown
		}
		parts = append(parts, fmt.Sprintf(format, math.Abs(*c.FiveDay)))
	}
	if c.Stale {
		text := fmt.Sprintf(whatReport, dayText(c.Report))
		if y := c.RevenueYoY; y != nil {
			side := revenueMore
			if *y < 0 {
				side = revenueLess
			}
			text += fmt.Sprintf(whatRevenue, side, math.Abs(*y))
		}
		parts = append(parts, text)
	}
	if reportSoon(c, today) {
		parts = append(parts, fmt.Sprintf(whatEarnings, dayText(c.Earnings)))
	}
	return strings.Join(parts, countSeparator)
}

// noteOf says where the price stands against the valuation.
func noteOf(c Company, nearest bool) string {
	switch {
	case c.Valued == "":
		return noteNoValue
	case c.Stale:
		return fmt.Sprintf(noteStale, dayText(c.Valued))
	case c.Lines == nil || c.Close <= 0:
		return noteNoClose
	}
	l, at := *c.Lines, func(v float64) string { return price(v, c.Currency) }
	switch {
	case c.Close <= l.BuyHigh:
		return fmt.Sprintf(noteInZone, at(l.BuyHigh))
	case nearest && fallTo(c) <= nearZone:
		return fmt.Sprintf(noteNearest, fallTo(c))
	case c.Close >= l.Trim:
		return fmt.Sprintf(noteTrim, at(l.Trim))
	case c.Close > l.FairHigh:
		return fmt.Sprintf(noteAboveFair, at(l.FairLow), at(l.FairHigh), at(l.Trim), (l.Trim-c.Close)/c.Close*100)
	case c.Close >= l.FairLow:
		return fmt.Sprintf(noteFair, at(l.FairLow), at(l.FairHigh))
	}
	return fmt.Sprintf(noteBetween, at(l.FairLow), at(l.FairHigh))
}
