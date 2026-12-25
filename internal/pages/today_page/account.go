package today_page

import (
	"fmt"
	"math"
	"strings"
)

// Decide is the thing to decide about s: it names the contracts, "TSM 300 put" and the expiry day, and says why.
func Decide(s Structure) Decision {
	what := s.Kind
	if len(s.Terms) > 0 {
		what = strings.Join(s.Terms, " / ")
	}
	expiry := string(s.Expiry)
	if expiry != "" {
		expiry = fmt.Sprintf(decisionExpiry, dayText(s.Expiry))
	}
	why := []string{s.Kind}
	if s.Why != "" {
		why = append(why, s.Why)
	}
	if s.Account != "" {
		why = append(why, fmt.Sprintf(decisionAccount, s.Account))
	}
	return Decision{Act: true, Title: s.Symbol + " " + what + decisionSeparator + expiry, Detail: strings.Join(why, sentenceEnd)}
}

func account(a Account, reason string) accountVM {
	out := accountVM{Title: titleAccount, Reason: reason, Items: []itemVM{},
		Link: linkVM{linkHousehold, pathHousehold}}
	if reason != "" {
		return out
	}
	for _, d := range a.Items {
		item := itemVM{Tag: tagWarn, Tone: "warn", Title: d.Title, Detail: d.Detail}
		if d.Act {
			item.Tag, item.Tone = tagAct, "act"
		}
		out.Items = append(out.Items, item)
	}
	lead := nothingToDo
	if len(out.Items) > 0 {
		lead = fmt.Sprintf(somethingToDo, len(out.Items))
	}
	out.Sentence = lead + clauseSeparator + cashSentence(a.Cash) + sentenceEnd
	return out
}

// cashSentence says whether the cash and the SGOV pay for every sold put. The total is the family page's own.
func cashSentence(c CashAfter) string {
	switch {
	case c.Reason != "":
		return fmt.Sprintf(cashUnknown, c.Reason)
	case c.Text == "":
		return fmt.Sprintf(cashUnknown, cashUnreadable)
	}
	// without SGOV the figure is the family page's own text
	left := c.Total + c.Sgov
	figure := money(left)
	if math.Round(c.Sgov) == 0 && c.Text != "" {
		figure = strings.TrimPrefix(c.Text, minus)
	}
	text := fmt.Sprintf(cashEnough, figure)
	if left < 0 {
		text = fmt.Sprintf(cashShort, figure)
	}
	if math.Round(c.Sgov) != 0 {
		text += fmt.Sprintf(cashSgovSplit, c.Text, money(c.Sgov))
	}
	if c.NoSgov {
		text += cashNoSgov
	}
	if c.CashOnly {
		text += cashOnlyNote
	}
	return text
}
