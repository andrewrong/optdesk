package option_candidates_page

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/andrewrong/optdesk/internal/pages/shared"

	"github.com/andrewrong/optdesk/internal/compute/buypriceapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

type gap struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Text   string `json:"text"`
}

func mkGap(reason, text string) gap { return gap{Kind: "gap", Reason: reason, Text: text} }

type valueCell struct {
	Text   string       `json:"text"`
	Value  *json.Number `json:"value"`
	Badges []string     `json:"badges"`
	Tone   string       `json:"tone"`
}

func textCell(text string) valueCell {
	return valueCell{Text: text, Badges: []string{}, Tone: "none"}
}

func unreadableCell() gap { return mkGap("unreadable", unreadable) }

// numCell shows the stored decimal text as it is, with the text as its sort value.
func numCell(text string) any {
	v, ok := numberLiteral(text)
	if !ok {
		return unreadableCell()
	}
	c := textCell(text)
	c.Value = &v
	return c
}

func numCellPtr(p *string) any {
	if p == nil {
		return textCell(dash)
	}
	return numCell(*p)
}

func intCell(n int) any { return numCell(strconv.Itoa(n)) }

func rankCell(p *int) any {
	if p == nil {
		return textCell(dash)
	}
	return intCell(*p)
}

// textCellOf shows the stored decimal text as written by format, with the stored text as its sort value.
func textCellOf(text string, format func(string) (string, bool)) any {
	shown, ok := format(text)
	v, isNum := numberLiteral(text)
	if !ok || !isNum {
		return unreadableCell()
	}
	c := textCell(shown)
	c.Value = &v
	return c
}

func formatCellPtr(p *string, format func(string) (string, bool)) any {
	if p == nil {
		return textCell(dash)
	}
	return textCellOf(*p, format)
}

func yieldCell(p *string) any { return formatCellPtr(p, percentText) }

func deltaCell(p *string) any {
	return formatCellPtr(p, func(s string) (string, bool) {
		t, ok := fixedText(s, 2)
		return minusText(t), ok
	})
}

func ivCell(p *string) any { return formatCellPtr(p, percentText) }

// moneyCell is a USD money cell; moneyCellIn writes it in the currency of the row.
func moneyCell(text string) any { return moneyCellIn(text, currencyUSD) }

func moneyCellIn(text, currency string) any { return textCellOf(text, moneyIn(currency)) }

func plainCell(s string) any {
	if s == "" {
		return textCell(dash)
	}
	return textCell(s)
}

func dayCell(d contracts.Day) any { return plainCell(string(d)) }

func dayCellPtr(p *contracts.Day) any {
	if p == nil {
		return textCell(dash)
	}
	return dayCell(*p)
}

func earningsCell(c store.Candidate) any {
	if c.NextEarnings == nil {
		return earningsGap(c.EarningsState)
	}
	cell := earningsDateCell(*c.NextEarnings)
	if vc, ok := cell.(valueCell); ok && c.EarningsState != "" {
		vc.Badges = append(vc.Badges, c.EarningsState)
		return vc
	}
	return cell
}

func marksCell(c store.Candidate) any {
	marks, err := parseMarks(c.Marks)
	if err != nil {
		return unreadableCell()
	}
	cell := textCell(dash)
	// Collection first (which chain was read, and why), then the marks of the strategy screening.
	if note := dataSourceNote(c, marks); note != "" {
		cell.Badges = append(cell.Badges, note)
	}
	for _, m := range marks {
		if m == markEodFallback {
			continue // said by the data source note
		}
		if m == buypriceapi.MarkValuation || m == buypriceapi.MarkHand {
			continue // the source of the price is the badge of the strip and the short list, not a mark
		}
		if strings.HasPrefix(m, markSpotQuotePrefix) || m == markSpotChain {
			continue // the day of the spot is the note of the card
		}
		if strings.HasPrefix(m, markChainDayPrefix) {
			continue // said by the data source note
		}
		if h, ok := markHints[m]; ok {
			m += fitSeparator + h
		}
		cell.Badges = append(cell.Badges, m)
	}
	return cell
}

// dataSourceNote says where the option data of the row is from: the open of the session day, or the eod chain of
// an earlier day with the reason it was used. "" when the row has neither a fallback mark nor a session day.
func dataSourceNote(c store.Candidate, marks []string) string {
	if slices.Contains(marks, markEodFallback) {
		day := markDay(marks, markChainDayPrefix)
		if day == "" {
			return strings.TrimSpace(zhSourceEod) + zhSourceEodWhy
		}
		return zhSourceEod + monthDay(day) + zhSourceEodWhy
	}
	if c.SessionDay == "" {
		return ""
	}
	return zhSourceOpen + monthDay(string(c.SessionDay))
}

func fitCell(c store.Candidate) any {
	fits, err := parseFits(c.Fits)
	if err != nil {
		return unreadableCell()
	}
	cell := textCell(dash)
	for _, f := range fits {
		word := f[1]
		if h, ok := fitHints[word]; ok {
			word = h
		}
		cell.Badges = append(cell.Badges, f[0]+fitSeparator+word)
	}
	return cell
}

// statusWords are the words shown for the stored status of a row.
var statusWords = map[string]string{"ok": zhX1, "blocked": zhX2, "unknown": zhX3}

func statusCell(c store.Candidate) any {
	word := statusWords[c.Status]
	if word == "" {
		word = c.Status
	}
	cell := textCell(word)
	cell.Badges = []string{word}
	switch c.Status {
	case "ok":
		cell.Tone = "up"
	case "blocked":
		cell.Tone = "down"
	default:
		cell.Tone = "flat"
	}
	return cell
}

func contractCell(c store.Candidate) any {
	return textCell(c.Right + fitSeparator + c.Strike + fitSeparator + string(c.Expiry))
}

// guardCell is the reason of the guard gate, or the pass.
func guardCell(c store.Candidate) any {
	gates, err := shared.ParseGates(c.Gates)
	if err != nil {
		return unreadableCell()
	}
	for _, g := range gates {
		if g.Gate == "guard" {
			if g.Status == "pass" {
				return textCell(passText)
			}
			return textCell(reasonText(g.Reason))
		}
	}
	return textCell(dash)
}

// reasonsCell is the reasons of the gates in one line.
func reasonsCell(c store.Candidate) any {
	gates, err := shared.ParseGates(c.Gates)
	if err != nil {
		return unreadableCell()
	}
	return plainCell(reasonsLine(reasonsOf(gates)))
}

type column struct {
	ID    string  `json:"id"`
	Label string  `json:"label"`
	Align string  `json:"align"`
	Hint  *string `json:"hint"`
}

// colDef is a column and the way its cell is read from a stored row.
type colDef struct {
	column
	cell func(store.Candidate) any
	// cellAt, when set, is used instead of cell: it reads the cell by the row's position in the table.
	cellAt func(int, store.Candidate) any
}

func col(id, label, align string, cell func(store.Candidate) any) colDef {
	return colDef{ID: id, Label: label, Align: align, cell: cell}
}

func (d colDef) hinted(h string) colDef {
	d.Hint = &h
	return d
}

func company(c store.Candidate) any { return plainCell(c.Issuer) }
func alias(c store.Candidate) any   { return plainCell(c.Alias) }

var (
	colRank      = col("rank", zhX4, "right", func(c store.Candidate) any { return rankCell(c.Rank) })
	colCompany   = col("company", zhX5, "left", company)
	colAlias     = col("alias", zhX6, "left", alias)
	colExpiry    = col("expiry", zhX7, "left", func(c store.Candidate) any { return dayCell(c.Expiry) })
	colDTE       = col("dte", "DTE", "right", func(c store.Candidate) any { return intCell(c.DTE) })
	colStrike    = col("strike", zhX8, "right", func(c store.Candidate) any { return numCell(c.Strike) })
	colBid       = col("bid", bidLabel, "right", func(c store.Candidate) any { return moneyCell(c.BidEod) }).hinted(bidHint)
	colYield     = col("yield", zhX9, "right", func(c store.Candidate) any { return yieldCell(c.AnnualizedYield) })
	colBreakEven = col("break_even", zhX10, "right", func(c store.Candidate) any { return moneyCell(c.BreakEven) })
	colDelta     = col("delta", "Delta", "right", func(c store.Candidate) any { return deltaCell(c.Delta) })
	colIV        = col("iv", "IV", "right", func(c store.Candidate) any { return ivCell(c.Iv) })
	colITM       = colDef{ID: itmID, Label: zhX11, Align: "right", Hint: new(itmHint)}
	colExcess    = colDef{ID: excessID, Label: zhX12, Align: "right"}
	colMarks     = col("marks", zhX13, "left", marksCell)
	colFit       = col("fit", fundsLabel, "left", fitCell)
	colEarnings  = col("next_earnings", zhX14, "left", earningsCell)
	colExtrinsic = col("extrinsic", zhX15, "right", func(c store.Candidate) any { return numCellPtr(c.Extrinsic) })
	colExDate    = col("next_ex_date", zhX16, "left", func(c store.Candidate) any { return dayCellPtr(c.NextExDate) })
	colExAmount  = col("ex_amount", zhX17, "right", func(c store.Candidate) any { return numCellPtr(c.ExAmount) })
	colStatus    = col("status", zhX18, "left", statusCell)
	colGuard     = col("guard", zhX19, "left", guardCell)
	colContract  = col("contract", zhX20, "left", contractCell)
	colReasons   = col("reasons", zhX21, "left", reasonsCell)
)

var otherColumns = []colDef{colCompany, colContract, colAlias, colStatus, colReasons}
