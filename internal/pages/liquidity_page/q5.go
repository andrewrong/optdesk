package liquidity_page

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

const lookaheadDays = 28

// calendarText says what a calendar day of the rules is.
func calendarText(kind string) string {
	switch kind {
	case kindMonthEnd:
		return zhCalendarText1
	case kindQuarterEnd:
		return zhCalendarText2
	}
	return zhCalendarText3
}

// ruleKindEvents are event kinds that the calendar rules also produce.
var ruleKindEvents = map[string]bool{"quarter_end": true, "us_tax": true}

// eventNames mirrors the event name table of macro_page (conventions); that table is not exported, so the
// names are repeated here. An unknown kind is shown as it is.
var eventNames = map[string]string{
	"cpi": "CPI", "employment_situation": zhEventEmployment, "pce": "PCE", "gdp": "GDP", "ppi": "PPI",
	"retail_sales": zhEventRetail, "jolts": "JOLTS", "h41": "H.4.1", "fomc": zhEventFOMC,
	"fomc_minutes": zhEventMinutes, "boj": zhEventBoJ, "quarter_end": zhEventQuarterEnd, "us_tax": zhEventUSTax,
}

func eventName(kind string) string {
	if n, ok := eventNames[kind]; ok {
		return n
	}
	return kind
}

func (b *build) q5(day time.Time) questionJSON {
	from, to := dayOf(day.AddDate(0, 0, 1)), dayOf(day.AddDate(0, 0, lookaheadDays))
	items := []calendarItemJSON{}
	var words []string
	for _, c := range b.cal {
		if c.Day >= from && c.Day <= to {
			items = append(items, calendarItemJSON{c.Day, c.Kind, calendarText(c.Kind)})
			words = append(words, fmt.Sprintf("%s %s", c.Day, kindWords(c.Kind)))
		}
	}
	events := 0
	ruleDays := map[string]bool{}
	for _, it := range items {
		ruleDays[string(it.Day)] = true
	}
	for _, e := range b.in.Events {
		if e.Day >= from && e.Day <= to {
			if ruleKindEvents[e.Text] && ruleDays[string(e.Day)] {
				continue // the rule day of the same date already says it
			}
			items = append(items, calendarItemJSON{e.Day, "event", eventName(e.Text)})
			events++
		}
	}
	slices.SortStableFunc(items, func(a, c calendarItemJSON) int { return strings.Compare(string(a.Day), string(c.Day)) })
	sum := fmt.Sprintf(zhQ51, from, to)
	if len(words) > 0 {
		sum = fmt.Sprintf(zhQ52, from, to, len(words), strings.Join(words, zhQ53))
	}
	sum += fmt.Sprintf(zhQ54, events)
	return questionJSON{ID: "q5", Title: titleQ5, Summary: sum, Charts: []chartSetJSON{}, Calendar: items}
}
