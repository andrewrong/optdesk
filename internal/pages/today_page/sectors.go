package today_page

import (
	"cmp"
	"fmt"
	"math"
	"slices"

	"github.com/andrewrong/optdesk/internal/compute/sectortrendapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

func sectors(s Sectors, reason string) sectorsVM {
	out := sectorsVM{Title: titleSectors, Reason: reason, Rows: []sectorRowVM{}}
	if reason != "" {
		return out
	}
	all := slices.Clone(s.Funds)
	if len(all) == 0 {
		out.Reason = textNoData
		return out
	}
	slices.SortStableFunc(all, func(a, b Sector) int { return cmp.Compare(b.Gap, a.Gap) })
	shown := all
	if len(all) > topSectors+bottomSectors {
		shown = append(slices.Clone(all[:topSectors]), all[len(all)-bottomSectors:]...)
	}
	largest := 0.0
	for _, f := range shown {
		largest = math.Max(largest, math.Abs(f.Gap))
	}
	for _, f := range shown {
		width := 0.0
		if largest > 0 {
			width = math.Abs(f.Gap) / largest * 50
		}
		out.Rows = append(out.Rows, sectorRowVM{Name: f.Name, Text: signed(f.Gap, 1), Up: f.Gap >= 0, Width: fmt.Sprintf("%.1f", width)})
	}
	out.Sentence = sectorSentence(all)
	out.Footnote = fmt.Sprintf(footSectors, dayText(s.Day), len(shown), len(all))
	return out
}

// sectorSentence names the three best funds ahead of the market and the two worst behind it; all is sorted.
func sectorSentence(all []Sector) string {
	var up, down []string
	for _, f := range all {
		if f.Gap > 0 && len(up) < 3 {
			up = append(up, f.Name)
		}
	}
	for _, f := range slices.Backward(all) {
		if f.Gap < 0 && len(down) < 2 {
			down = append(down, f.Name)
		}
	}
	switch {
	case len(up) > 0 && len(down) > 0:
		return fmt.Sprintf(sectorsBoth, joinNames(up), joinNames(down))
	case len(up) > 0:
		return fmt.Sprintf(sectorsUp, joinNames(up))
	}
	return fmt.Sprintf(sectorsDown, joinNames(down))
}

func stateWord(state string) (string, string) {
	switch state {
	case sectortrendapi.StateRising:
		return stateRising, "up"
	case sectortrendapi.StateTurningUp:
		return stateTurningUp, "up"
	case sectortrendapi.StateTurningDown:
		return stateTurnDown, "down"
	case sectortrendapi.StateFalling:
		return stateFalling, "down"
	}
	return stateUnclear, "none"
}

// monthDay is "12-24".
func monthDay(d contracts.Day) string {
	if len(d) == len("2006-01-02") {
		return string(d[5:])
	}
	return string(d)
}

func trend(r sectortrendapi.Result, reason string) trendVM {
	out := trendVM{Title: titleTrend, Reason: reason, Heads: []string{}, Rows: []trendRowVM{},
		Legend: trendLegend(), Link: linkVM{linkMarket, pathMarket}}
	switch {
	case reason != "":
		return out
	case r.Reason != "" || len(r.Weeks) == 0:
		out.Reason = textNoData
		return out
	}
	last := r.Weeks[len(r.Weeks)-1]
	out.Heads = []string{dayText(r.Weeks[0].To), dayText(r.Weeks[len(r.Weeks)/2].To), headThisWeek}
	groups := map[string][]string{}
	for _, f := range r.Funds {
		word, tone := stateWord(f.State)
		row := trendRowVM{Name: f.Name, State: word, Tone: tone, Near: withSign(f.Near), Cells: []cellVM{}}
		for i, c := range f.Cells {
			if i >= len(r.Weeks) {
				break
			}
			row.Cells = append(row.Cells, cellVM{Title: fmt.Sprintf(cellTitle, monthDay(r.Weeks[i].To), withSign(c.Gap)), Band: c.Band})
		}
		out.Rows = append(out.Rows, row)
		groups[word] = append(groups[word], f.Name)
	}
	out.Sentence = trendSentence(groups)
	out.Footnote = fmt.Sprintf(footTrend, dayText(last.To))
	return out
}

// trendSentence lists the funds of each state, the unclear ones last.
func trendSentence(groups map[string][]string) string {
	text := ""
	for _, word := range []string{stateRising, stateTurningUp, stateTurnDown, stateFalling, stateUnclear} {
		if names := groups[word]; len(names) > 0 {
			if text != "" {
				text += clauseSeparator
			}
			text += fmt.Sprintf(stateGroup, word, joinNames(names))
		}
	}
	if text == "" {
		return trendNone
	}
	return text + sentenceEnd
}
