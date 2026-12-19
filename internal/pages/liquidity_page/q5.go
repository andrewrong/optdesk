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
	"cpi": "CPI", "employment_situation": zhEventEmployment, "pce": zhEventPCE, "gdp": zhEventGDP, "ppi": "PPI",
	"retail_sales": zhEventRetail, "jolts": "JOLTS", "h41": zhEventH41, "fomc": zhEventFOMC,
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
			words = append(words, fmt.Sprintf(zhCalDayText, b.dayText(c.Day), kindWords(c.Kind)))
		}
	}
	ruleDays := map[string]bool{}
	for _, it := range items {
		ruleDays[string(it.Day)] = true
	}
	var events []calendarItemJSON
	for _, e := range b.in.Events {
		if e.Day >= from && e.Day <= to && (!ruleKindEvents[e.Text] || !ruleDays[string(e.Day)]) {
			events = append(events, calendarItemJSON{e.Day, "event", eventName(e.Text)})
		}
	}
	items = mergeByDay(append(items, events...))
	sum := fmt.Sprintf(zhQ5None, b.dayText(from), b.dayText(to))
	if len(words) > 0 {
		sum = fmt.Sprintf(zhQ5Some, b.dayText(from), b.dayText(to), len(words), strings.Join(words, zhQ53))
	}
	sum += fmt.Sprintf(zhQ5Events, len(events))
	return questionJSON{ID: "q5", Title: titleQ5, Summary: sum, Charts: []chartSetJSON{}, Calendar: items}
}

// mergeByDay makes one row of the items of a day, ascending by day: the texts are joined, the date carries the
// day of the week, and the kind is the one of the first item of the day (the rule items come first).
func mergeByDay(items []calendarItemJSON) []calendarItemJSON {
	slices.SortStableFunc(items, func(a, c calendarItemJSON) int { return strings.Compare(string(a.Day), string(c.Day)) })
	out := []calendarItemJSON{}
	var texts []string
	flush := func() {
		if n := len(out); n > 0 {
			out[n-1].Text = monthDayWeek(out[n-1].Day) + " " + strings.Join(texts, zhQ53)
		}
	}
	for _, it := range items {
		if n := len(out); n == 0 || out[n-1].Day != it.Day {
			flush()
			out = append(out, it)
			texts = nil
		}
		texts = append(texts, it.Text)
	}
	flush()
	return out
}
