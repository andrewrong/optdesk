package risk_page

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/andrewrong/optdesk/internal/compute/blockapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
)

const (
	// spotMaxAgeSessions is how many session days may have passed since a close for it to still be the spot.
	spotMaxAgeSessions = 3
	// maxText is the longest meaning or note of the page schema, in characters.
	maxText = 200
)

// spotsOf is the spot of each underlying that has a recent enough close; old is the day of the newest close of
// each underlying whose close is too old to use.
func spotsOf(l loaded) (spots map[string]string, old map[string]contracts.Day) {
	spots, old = map[string]string{}, map[string]contracts.Day{}
	for sym, cl := range l.closes {
		after := 0
		for _, d := range l.in.SessionDays {
			if d > cl.Day {
				after++
			}
		}
		if after > spotMaxAgeSessions {
			old[sym] = cl.Day
			continue
		}
		spots[sym] = cl.Price
	}
	return spots, old
}

// converted is true when the dollar Delta of the line is a number of dollars, so it is part of the total.
func converted(ln blockapi.RiskLine) bool {
	return ln.DollarDelta.Gap == "" && ln.Currency != instrumentclass.CurrencyJPY
}

// writeCoverage writes beside the total how many underlyings it counts and misses, and their codes: in the
// meaning of the block, or in the notes when the codes do not fit there.
func writeCoverage(p *pageJSON, lines []blockapi.RiskLine, old map[string]contracts.Day) {
	var counted, missing []string
	for _, ln := range lines {
		if converted(ln) {
			counted = append(counted, ln.Key)
			continue
		}
		missing = append(missing, ln.Key+missingWhy(ln, old))
	}
	if len(counted)+len(missing) == 0 {
		return
	}
	counts := fmt.Sprintf(textCoverageCounts, len(counted), len(missing))
	if p.Delta.Total != nil {
		p.Delta.Total.Text += textMeaningJoin + counts
	}
	in := textMeaningJoin + codeList(textCounted, counted)
	out := textMeaningJoin + codeList(textMissing, missing)
	if full := p.Delta.Meaning + in + out; utf8.RuneCountInString(full) <= maxText {
		p.Delta.Meaning = full
		return
	}
	p.Delta.Meaning += textMeaningJoin + counts + textCodesInNotes
	p.Notes = append(p.Notes, notesOf(textCounted, counted)...)
	p.Notes = append(p.Notes, notesOf(textMissing, missing)...)
}

// missingWhy is why the line is not in the total, in brackets.
func missingWhy(ln blockapi.RiskLine, old map[string]contracts.Day) string {
	switch {
	case ln.DollarDelta.Gap == "":
		return textNoFx
	case ln.DollarDelta.Gap != "missing_quote":
		return textNotComputed
	case old[ln.Key] != "":
		return fmt.Sprintf(textOldClose, old[ln.Key])
	}
	return textNoSpot
}

// codeList is the count of the codes followed by them, under the format of head.
func codeList(head string, codes []string) string {
	text := fmt.Sprintf(head, len(codes))
	if len(codes) > 0 {
		text += textReasonColon + strings.Join(codes, textNameSep)
	}
	return text
}

// notesOf is codeList cut between codes into notes of at most maxText characters; no code gives no note.
func notesOf(head string, codes []string) []string {
	if len(codes) == 0 {
		return nil
	}
	var out []string
	note := fmt.Sprintf(head, len(codes)) + textReasonColon + codes[0]
	for _, code := range codes[1:] {
		if utf8.RuneCountInString(note+textNameSep+code) > maxText {
			out, note = append(out, note), code
			continue
		}
		note += textNameSep + code
	}
	return append(out, note)
}
