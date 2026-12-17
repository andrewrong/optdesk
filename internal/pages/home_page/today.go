package home_page

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	noticesHref    = "/options/notices"
	structuresHref = "/options/structures"
	dataHealthHref = "/data-health"
	maxTodayItems  = 6
	maxDecideRows  = 3
)

type todayItem struct {
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Text     string `json:"text"`
	Href     string `json:"href"`
}

type todayDecide struct {
	Title    string `json:"title"`
	Rows     []Link `json:"rows"`
	MoreText string `json:"more_text,omitempty"`
}

type today struct {
	Title    string      `json:"title"`
	Text     string      `json:"text"`
	Items    []todayItem `json:"items"`
	Decide   todayDecide `json:"decide"`
	DataLine *Link       `json:"data_line,omitempty"`
}

type noticeRow struct {
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Contract string `json:"contract"`
	Expiry   string `json:"expiry"`
	Facts    []struct {
		Label string `json:"label"`
		Text  string `json:"text"`
	} `json:"facts"`
}

type noticesView struct {
	Accounts []struct {
		Alias   string      `json:"alias"`
		Notices []noticeRow `json:"notices"`
	} `json:"accounts"`
}

type structuresView struct {
	Groups []struct {
		Rows []struct {
			Symbol     string `json:"symbol"`
			Href       string `json:"href"`
			KindText   string `json:"kind_text"`
			ExpiryText string `json:"expiry_text"`
		} `json:"rows"`
	} `json:"groups"`
}

// buildToday reads the notices and structures members. A member that failed
// (its Err field set) or does not parse gives an empty part and one gap in
// ov.Gaps; it returns the number of gaps added. gapCount is the card gap count
// the data line is shown for.
func buildToday(in Input, ov *overview, gapCount int) (today, int) {
	t := today{Title: todayTitle, Items: []todayItem{}, Decide: todayDecide{Title: decideTitle, Rows: []Link{}}}
	added := 0
	addGap := func(text string) {
		ov.Gaps = append(ov.Gaps, gapItem{Card: todayTitle, Text: text})
		added++
	}
	items, err := noticeItems(in.Notices)
	switch {
	case in.NoticesErr != "":
		addGap(noticesGapText)
	case err != nil:
		addGap(noticesGapText)
	default:
		t.Items = items
	}
	rows, more, err := decideRows(in.Structures)
	switch {
	case in.StructuresErr != "":
		addGap(structuresGapText)
	case err != nil:
		addGap(structuresGapText)
	default:
		t.Decide.Rows, t.Decide.MoreText = rows, more
	}
	if gapCount+added > 0 {
		t.DataLine = &Link{Href: dataHealthHref, Text: gapLine(gapCount + added)}
	}
	if len(t.Items) == 0 && len(t.Decide.Rows) == 0 && gapCount+added == 0 {
		t.Text = todayNothing
	}
	return t, added
}

func zhPart(title string) string {
	zh, _, _ := strings.Cut(title, " ")
	return zh
}

func noticeItems(doc []byte) ([]todayItem, error) {
	out := []todayItem{}
	if len(doc) == 0 {
		return out, nil
	}
	var v noticesView
	if err := json.Unmarshal(doc, &v); err != nil {
		return nil, fmt.Errorf("notices: %w", err)
	}
	for _, sev := range []string{"act", "warn"} {
		for _, a := range v.Accounts {
			hasUsage := hasMarginUsage(a.Notices)
			for _, n := range a.Notices {
				if n.Severity != sev || len(out) >= maxTodayItems {
					continue
				}
				who := n.Contract
				if who == "" || who == "—" {
					who = n.Expiry
				}
				facts := map[string]string{}
				for _, f := range n.Facts {
					zh, _, _ := strings.Cut(f.Label, " ")
					facts[zh] = f.Text
				}
				text := who + noticeSep + zhPart(n.Title)
				if _, isShort := facts[factDue]; isShort && hasUsage {
					continue
				}
				if due, ok := facts[factDue]; ok {
					text = fmt.Sprintf(cashShortFmt, who, due, facts[factAvailable], strings.TrimPrefix(facts[factLeft], "-"))
				}
				if cur, ok := facts[factUsage]; ok {
					text = usageItemText(a.Alias, facts, cur)
				}
				out = append(out, todayItem{Severity: sev, Title: zhPart(n.Title), Text: text, Href: noticesHref})
			}
		}
	}
	return out, nil
}

// hasMarginUsage reports whether one of the notices of an account is a margin_usage notice; the account is then
// judged by margin, so its cash_short notices are not shown.
func hasMarginUsage(ns []noticeRow) bool {
	for _, n := range ns {
		for _, f := range n.Facts {
			if zh, _, _ := strings.Cut(f.Label, " "); zh == factUsage {
				return true
			}
		}
	}
	return false
}

func decideRows(doc []byte) ([]Link, string, error) {
	rows := []Link{}
	if len(doc) == 0 {
		return rows, "", nil
	}
	var v structuresView
	if err := json.Unmarshal(doc, &v); err != nil {
		return nil, "", fmt.Errorf("structures: %w", err)
	}
	if len(v.Groups) == 0 {
		return rows, "", nil
	}
	all := v.Groups[0].Rows
	for i, r := range all {
		if i >= maxDecideRows {
			break
		}
		href := r.Href
		if !strings.HasPrefix(href, "/") {
			href = structuresHref
		}
		rows = append(rows, Link{Href: href, Text: strings.TrimSpace(r.Symbol + " " + r.KindText + " " + r.ExpiryText)})
	}
	more := ""
	if len(all) > maxDecideRows {
		more = fmt.Sprintf(decideMoreFmt, len(all)-maxDecideRows)
	}
	return rows, more, nil
}

// usageItemText is the line of a margin_usage notice: the alias, the current and the projected ratio with the
// two limits, and the source text when it is an estimate.
func usageItemText(alias string, facts map[string]string, current string) string {
	limit := func(s string) string { return strings.Replace(s, ".0%", "%", 1) }
	text := fmt.Sprintf(usageFmt, alias, current, facts[factProjected], limit(facts[factWarn]), limit(facts[factAct]))
	if src := facts[factSource]; strings.HasPrefix(src, estimatePrefix) {
		text += usageSourceSep + src
	}
	return text
}
