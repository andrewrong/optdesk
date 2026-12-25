package today_page

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// comingDay is the events of one day.
type comingDay struct {
	day      contracts.Day
	reports  []string
	kinds    []string
	priority bool
}

// comingList are the days of the next weeks, the ones with a priority event first chosen, in date order.
func comingList(events []Event, today contracts.Day) []comingDay {
	byDay := map[contracts.Day]*comingDay{}
	for _, e := range events {
		days, ok := daysBetween(today, e.Day)
		if !ok || days < 0 || days > comingDays || (e.Company == "" && eventName(e.Kind) == "") {
			continue
		}
		d := byDay[e.Day]
		if d == nil {
			d = &comingDay{day: e.Day}
			byDay[e.Day] = d
		}
		if e.Company != "" {
			d.reports = append(d.reports, e.Company)
			continue
		}
		if !slices.Contains(d.kinds, e.Kind) {
			d.kinds = append(d.kinds, e.Kind)
		}
		d.priority = d.priority || priorityKind(e.Kind)
	}
	all := make([]comingDay, 0, len(byDay))
	for _, d := range byDay {
		all = append(all, *d)
	}
	byDate := func(a, b comingDay) int { return cmp.Compare(a.day, b.day) }
	slices.SortFunc(all, func(a, b comingDay) int {
		if a.priority != b.priority {
			if a.priority {
				return -1
			}
			return 1
		}
		return byDate(a, b)
	})
	all = all[:min(len(all), maxComing)]
	slices.SortFunc(all, byDate)
	return all
}

func coming(c Coming, today contracts.Day, rising bool, reason string) comingVM {
	out := comingVM{Title: titleComing, Reason: reason, Rows: []comingRowVM{}}
	if reason != "" {
		return out
	}
	if c.NoReports {
		out.Reason = comingNoReports
	}
	list := comingList(c.Events, today)
	var first []string
	noted := false
	for _, d := range list {
		var parts []string
		if len(d.reports) > 0 {
			parts = append(parts, joinNames(d.reports)+reportsSuffix)
		}
		row := comingRowVM{Date: dayText(d.day)}
		for _, k := range d.kinds {
			parts = append(parts, eventName(k))
			if (k == "employment_situation" || k == "cpi") && !slices.Contains(first, eventName(k)) {
				first = append(first, eventName(k))
			}
			if k == "boj" && c.HoldsJapan && !noted {
				row.Note, noted = noteJapan, true
			}
		}
		row.Text = joinNames(parts)
		out.Rows = append(out.Rows, row)
	}
	switch {
	case len(list) == 0:
		out.Sentence = comingNone
	case len(first) == 2 && rising:
		out.Sentence = fmt.Sprintf(comingRising, strings.Join(first, wordAnd))
	case len(first) > 0:
		out.Sentence = fmt.Sprintf(comingLead, strings.Join(first, wordAnd))
	default:
		out.Sentence = comingPlain
	}
	return out
}
