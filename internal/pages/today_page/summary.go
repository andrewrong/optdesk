package today_page

import (
	"fmt"
	"math"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// read is what every block gave, for the summary and the data times.
type read struct {
	macro         Macro
	macroReason   string
	sectors       Sectors
	firms         []Company
	firmsReason   string
	account       Account
	accountReason string
}

// expensiveCount is the valued companies with a close, and how many of them are at or above the trim line.
func expensiveCount(firms []Company) (valued, over int) {
	for _, c := range firms {
		if c.Lines != nil && c.Close > 0 {
			valued++
			if c.Close >= c.Lines.Trim {
				over++
			}
		}
	}
	return valued, over
}

func summary(r read, env environmentVM) summaryVM {
	return summaryVM{Sentence: headline(r), Cards: []cardVM{macroCard(r, env), companyCard(r), accountCard(r)}}
}

func headline(r read) string {
	var parts []string
	if s := r.macro.SP500; s != nil && s.Week != nil {
		format := summaryWeekUp
		if *s.Week < 0 {
			format = summaryWeekDown
		}
		parts = append(parts, fmt.Sprintf(format, math.Abs(*s.Week)))
	}
	if t := r.macro.Treasury; t != nil {
		switch moveEffect(t.Change, treasuryMove) {
		case effectHurt:
			parts = append(parts, fmt.Sprintf(summaryRatesUp, treasuryTenYear, t.Change, t.Level))
		case effectHelp:
			parts = append(parts, fmt.Sprintf(summaryRatesDown, treasuryTenYear, -t.Change, t.Level))
		default:
			parts = append(parts, fmt.Sprintf(summaryRatesFlat, treasuryTenYear, t.Level))
		}
	}
	text := strings.Join(parts, clauseSeparator)
	if firms := firmsLine(r); firms != "" {
		if text != "" {
			text += sentenceEnd
		}
		text += firms
	}
	if text == "" {
		return textReadFailed
	}
	return text + sentenceEnd
}

func firmsLine(r read) string {
	valued, over := expensiveCount(r.firms)
	if valued == 0 {
		return ""
	}
	var near []string
	for _, c := range nearestCompanies(r.firms) {
		if fallTo(c) <= nearZone {
			near = append(near, c.Name)
		}
	}
	tail := summaryNoneNear
	switch {
	case len(near) == 1:
		tail = fmt.Sprintf(summaryOnlyNear, near[0])
	case len(near) > 1:
		tail = fmt.Sprintf(summaryNear, joinNames(near))
	}
	return fmt.Sprintf(summaryValued, valued, over) + countSeparator + tail
}

func macroCard(r read, env environmentVM) cardVM {
	card := cardVM{Key: "macro", Label: cardMacro, Value: unknownValue, Tone: "none", Note: r.macroReason}
	t := r.macro.Treasury
	if t == nil {
		return card
	}
	card.Value = ratesFlat
	switch moveEffect(t.Change, treasuryMove) {
	case effectHurt:
		card.Value = ratesUp
	case effectHelp:
		card.Value = ratesDown
	}
	var hurt []string
	for _, row := range env.Rows {
		if row.Effect == effectHurt && row.Key != "treasury" {
			hurt = append(hurt, row.Label)
		}
	}
	card.Note = macroCalm
	if len(hurt) > 0 {
		card.Note = fmt.Sprintf(macroHurts, joinNames(hurt))
	}
	return card
}

func companyCard(r read) cardVM {
	card := cardVM{Key: "company", Label: cardCompany, Value: unknownValue, Tone: "none", Note: r.firmsReason}
	if r.firmsReason != "" {
		return card
	}
	valued, over := expensiveCount(r.firms)
	card.Value, card.Note = noExpensive, fmt.Sprintf(noteExpensive, valued)
	if over > 0 {
		card.Value, card.Tone = fmt.Sprintf(expensive, over), "warn"
	}
	return card
}

func accountCard(r read) cardVM {
	card := cardVM{Key: "account", Label: cardAccount, Value: unknownValue, Tone: "none", Note: r.accountReason}
	if r.accountReason != "" {
		return card
	}
	act := 0
	for _, d := range r.account.Items {
		if d.Act {
			act++
		}
	}
	n := len(r.account.Items)
	card.Value, card.Note = noThings, nothingToDo
	if n > 0 {
		card.Value, card.Note = fmt.Sprintf(countThings, n), fmt.Sprintf(noteThings, act, n-act)
	}
	return card
}

func dataTimes(r read) dataVM {
	out := dataVM{Title: titleData, Lines: []string{}}
	add := func(format string, d contracts.Day) {
		if d != "" {
			out.Lines = append(out.Lines, fmt.Sprintf(format, monthDay(d)))
		}
	}
	var newest contracts.Day
	for _, c := range r.firms {
		newest = max(newest, c.CloseDay)
	}
	add(dataPrices, newest)
	if m := r.macro.Vix; m != nil {
		add(dataVix, m.Day)
	}
	if m := r.macro.Treasury; m != nil {
		add(dataTreasury, m.Day)
	}
	if m := r.macro.HighYield; m != nil {
		add(dataSpread, m.Day)
	}
	if m := r.macro.SP500; m != nil {
		add(dataSP500, m.Day)
	}
	if m := r.macro.Overnight; m != nil {
		add(dataOvernight, m.Day)
	}
	add(dataSectors, r.sectors.Day)
	if len(out.Lines) == 0 {
		out.Lines = []string{dataNone}
	}
	return out
}
