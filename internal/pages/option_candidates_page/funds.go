package option_candidates_page

import (
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/optiontierapi"
	"github.com/andrewrong/optdesk/internal/store"
)

// The words of the one funds conclusion of a row (Verdict.Funds), shown by the list column and by the tier row.
var fundsWords = map[string]string{
	optiontierapi.FundsMarginOK:    zhFundsMarginOK,
	optiontierapi.FundsMarginHigh:  zhFundsMarginHigh,
	optiontierapi.FundsMarginShort: zhFundsMarginShort,
	optiontierapi.FundsCashOK:      zhFundsCashOK,
	optiontierapi.FundsCashShort:   zhFundsCashShort,
	optiontierapi.FundsUnknown:     zhFundsUnknown,
}

const (
	fundsLabel        = zhFundsLabel
	fundsEstimateMark = zhFundsEstimate
	fundsWhyNoMargin  = zhFundsNoMargin
	fundsUsageHead    = zhFundsUsageHead
)

// fundsWord is the word of a conclusion; an empty or unknown code is zhFundsUnknown.
func fundsWord(funds string) string {
	if w, ok := fundsWords[funds]; ok {
		return w
	}
	return fundsWords[optiontierapi.FundsUnknown]
}

// fundsEstimated: the cell that decides the conclusion of v is a margin account whose figure is an estimate.
func fundsEstimated(v optiontierapi.Verdict) bool {
	for _, c := range v.Cash {
		if c.Source != optiontierapi.SourceEstimate {
			continue
		}
		if v.FitAlias == "" || c.Alias == v.FitAlias {
			return true
		}
	}
	return false
}

// fundsHead is the conclusion with the alias that covers the row: the word, a separator and the alias.
func fundsHead(v optiontierapi.Verdict) string {
	head := fundsWord(v.Funds)
	if v.FitAlias != "" {
		head += zhFundsAliasSep + v.FitAlias
	}
	return head
}

// fundsCellOf is the list cell of the funds column: the same conclusion as the tier row, zhFundsEstimate as a badge when
// an estimated margin decides it.
func fundsCellOf(v optiontierapi.Verdict) valueCell {
	cell := textCell(fundsWord(v.Funds))
	if fundsEstimated(v) {
		cell.Badges = append(cell.Badges, fundsEstimateMark)
	}
	return cell
}

// marginLine is the line of a margin account in the funds field: the alias, the word, the usage after the new
// put, the estimate mark when it is one, and the day.
func marginLine(cc optiontierapi.CashCell, day string) string {
	usage, ok := roundDigits(cc.Usage, 2, 2)
	if !ok {
		return cc.Alias + aliasSep + cashNoFig + unreadable
	}
	word := fundsWords[optiontierapi.FundsMarginOK]
	switch cc.Level {
	case "high":
		word = fundsWords[optiontierapi.FundsMarginHigh]
	case "short":
		word = fundsWords[optiontierapi.FundsMarginShort]
	}
	var b strings.Builder
	b.WriteString(cc.Alias + aliasSep + word + fundsUsageHead + usage + "%")
	if cc.Source == optiontierapi.SourceEstimate {
		b.WriteString(zhFundsOpen + fundsEstimateMark + zhFundsClose)
	}
	b.WriteString(" (" + day + ")")
	return b.String()
}

// applyFunds writes the funds column of the main table of a short-put group from the verdicts of its rows:
// rows are the group's rows as judged (tier keys follow their positions), the main table lists the ok ones in
// the same order. Without a judged result the cells keep their text.
func applyFunds(g *group, rows []store.Candidate, j *judged) {
	if g.Main == nil || j == nil {
		return
	}
	n := 0
	for i, r := range rows {
		if r.Status != "ok" {
			continue
		}
		if n >= len(g.Main.Rows) {
			return
		}
		if _, has := g.Main.Rows[n].Cells[colFit.ID]; has {
			if v, ok := j.verdicts[tierKey(r, i)]; ok {
				g.Main.Rows[n].Cells[colFit.ID] = fundsCellOf(v)
			}
		}
		n++
	}
}
