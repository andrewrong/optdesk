package option_notices_page

import (
	"regexp"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

type gap struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

func mkGap(reason, text string) gap { return gap{Kind: "gap", Reason: reason, Text: text} }

type fact struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

type noticeRow struct {
	ID       string   `json:"id"`
	Code     string   `json:"code"`
	Severity string   `json:"severity"`
	Title    string   `json:"title"`
	Contract string   `json:"contract"`
	Expiry   *string  `json:"expiry"`
	Facts    []fact   `json:"facts"`
	Reasons  []string `json:"reasons"`
}

type cashRow struct {
	Day        string   `json:"day"`
	Currency   string   `json:"currency"`
	AmountText string   `json:"amount_text"`
	Puts       []putRow `json:"puts"`

	AvailableText *string `json:"available_text"`
	LeftText      *string `json:"left_text"`
}

// putRow is one stored short put behind a cash day, as stored text; no per-put figure.
type putRow struct {
	Symbol       string `json:"symbol"`
	Expiry       string `json:"expiry"`
	StrikeText   string `json:"strike_text"`
	Right        string `json:"right"`
	QuantityText string `json:"quantity_text"`
}

// putsOf lists the short puts of rows that expire on day in currency, in stored order.
func putsOf(rows []store.Position, day contracts.Day, currency string) []putRow {
	out := []putRow{}
	for _, p := range rows {
		if (p.SecType != storedOption && p.SecType != instrumentclass.SecTypeOption) || (p.Right != "P" && !strings.EqualFold(p.Right, "put")) ||
			p.Expiry != string(day) || p.Currency != currency {
			continue
		}
		qty, short := strings.CutPrefix(p.Quantity, "-")
		if !short || strings.Trim(qty, "0.") == "" {
			continue
		}
		out = append(out, putRow{Symbol: clip(p.Symbol), Expiry: p.Expiry, StrikeText: clip(p.Strike), Right: "P",
			QuantityText: clip(qty)})
	}
	return out
}

type aliasBlock struct {
	Alias       string      `json:"alias"`
	Main        bool        `json:"main"`
	Status      string      `json:"status"`
	DataDay     *string     `json:"data_day"`
	Notices     []noticeRow `json:"notices"`
	CashByDate  []cashRow   `json:"cash_by_date"`
	CushionText *string     `json:"cushion_text"`
	Note        *string     `json:"note"`
	CushionHint *string     `json:"cushion_hint"`
	NoteHint    *string     `json:"note_hint"`
	CashGloss   *string     `json:"cash_gloss"`
}

// noCaptureBlock is the block of an alias with no stored capture.
func noCaptureBlock(alias string, main bool) aliasBlock {
	note := noteNoCapture
	return aliasBlock{Alias: clip(alias), Main: main, Status: "no_capture", Notices: []noticeRow{},
		CashByDate: []cashRow{}, Note: &note}
}

// staleBy reports whether dataDay is stale on buildDay. With session days it is fresh only when it
// is the last session not after buildDay or the session just before it; with none, or with no
// session on or before buildDay, it is stale when older than buildDay.
func staleBy(dataDay, buildDay contracts.Day, sessions []contracts.Day) bool {
	pos := -1
	for i, s := range sessions {
		if s <= buildDay {
			pos = i
		}
	}
	if pos < 0 {
		return dataDay < buildDay
	}
	return sessions[pos] != dataDay && (pos == 0 || sessions[pos-1] != dataDay)
}

// okBlock writes the block of an alias from the rule's result, in the rule's order. The status is
// stale by staleBy over sessions, the session days up to the build day. note is empty for no note.
func okBlock(alias string, main bool, dataDay, buildDay contracts.Day, sessions []contracts.Day, res compute.NoticeResult, note string,
	positions []store.Position, params compute.NoticeParams) aliasBlock {
	b := aliasBlock{Alias: clip(alias), Main: main, Status: "ok", Notices: make([]noticeRow, 0, len(res.Notices)),
		CashByDate: make([]cashRow, 0, len(res.CashByDate))}
	if staleBy(dataDay, buildDay, sessions) {
		b.Status = "stale"
	}
	dd := string(dataDay)
	b.DataDay = &dd
	for i, n := range res.Notices {
		b.Notices = append(b.Notices, noticeRowOf(alias, i, n, dataDay))
	}
	for _, c := range res.CashByDate {
		row := cashRow{Day: string(c.Day), Currency: clip(c.Currency),
			AmountText: clip(amountText(c.Amount, c.Currency)), Puts: putsOf(positions, c.Day, c.Currency)}
		if c.Available != "" && c.Left != "" {
			a, l := clip(amountText(c.Available, c.Currency)), clip(amountText(c.Left, c.Currency))
			row.AvailableText, row.LeftText = &a, &l
		}
		b.CashByDate = append(b.CashByDate, row)
	}
	gloss := cashGlossZh
	b.CashGloss = &gloss
	if res.Cushion != "" {
		t := clip(cushionHead + percentText(res.Cushion))
		b.CushionText = &t
		h := cushionHintText(params)
		b.CushionHint = &h
	}
	if res.Margin != nil {
		// the schema has no margin field: the usage line shares the cushion text, after the cushion.
		t := usageText(*res.Margin, params, dataDay)
		if b.CushionText != nil {
			t = *b.CushionText + usageSep + t
		}
		t = clip(t)
		b.CushionText = &t
	}
	if note != "" {
		b.Note = &note
		if note == noteNoGuard {
			h := noteHint
			b.NoteHint = &h
		}
	}
	return b
}

func noticeRowOf(alias string, i int, n compute.Notice, dataDay contracts.Day) noticeRow {
	row := noticeRow{ID: noticeID(alias, i, n.Code), Code: n.Code, Severity: n.Severity,
		Title: clip(noticeTitle(n.Code)), Contract: clip(contractText(n.Contract)), Facts: []fact{}, Reasons: []string{}}
	if n.Expiry != "" {
		e := string(n.Expiry)
		row.Expiry = &e
	}
	currency := ""
	for _, f := range n.Facts {
		if f.Label == "currency" {
			currency = f.Value
		}
	}
	for _, f := range n.Facts {
		if f.Label == "reason" {
			row.Reasons = append(row.Reasons, clip(reasonText(f.Value)))
			continue
		}
		text := f.Value
		switch f.Label {
		case "cushion", "current", "projected", "warn", "act", "idle":
			text = percentText(text)
		case "source":
			text = sourceText(text, dataDay)
		}
		if n.Code == "cash_short" && currency != "" &&
			(f.Label == "available" || f.Label == "due" || f.Label == "left") {
			text = wholeAmountText(text, currency)
		}
		row.Facts = append(row.Facts, fact{Label: clip(factLabel(f.Label)), Text: clip(text)})
	}
	return row
}

var zeroCents = regexp.MustCompile(`\.00( |$)`)

// wholeAmountText is amountText without the places of a whole amount: "-$30,553.00" gives
// "-$30,553"; an amount with cents keeps them.
func wholeAmountText(amount, currency string) string {
	text := amountText(amount, currency)
	if !decimalText.MatchString(amount) {
		return text
	}
	return zeroCents.ReplaceAllString(text, "$1")
}

// contractText re-renders the stored "<symbol> <expiry> <strike> <C|P>" contract in the text shared by all pages;
// a text of another shape stays as it is.
func contractText(stored string) string {
	f := strings.Fields(stored)
	if len(f) != 4 {
		return stored
	}
	return shared.ContractText(f[0], f[1], f[3], f[2], "")
}
