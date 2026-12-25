package risk_page

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
	"github.com/shopspring/decimal"
)

const (
	bookRiskStrategy = "book_risk"
	householdKey     = "household"
	maxReasonRunes   = 150
	stressSessions   = 4 // session days searched for book_risk results, the newest included
)

type stressMoney struct {
	Value json.Number `json:"value"`
	Text  string      `json:"text"`
}

type stressPoint struct {
	MoveText           string `json:"move_text"`
	PnLText            string `json:"pnl_text"`
	AssignmentCashText string `json:"assignment_cash_text"`
}

type stressRow struct {
	Name            string        `json:"name"`
	DataDay         string        `json:"data_day"`
	WorstLoss       stressMoney   `json:"worst_loss"`
	MoveText        string        `json:"move_text,omitempty"`
	AssignmentCash  *stressMoney  `json:"assignment_cash,omitempty"`
	ExcessRatioText string        `json:"excess_ratio_text,omitempty"`
	Ladder          []stressPoint `json:"ladder"`
}

type stressJSON struct {
	Title     string      `json:"title"`
	Meaning   string      `json:"meaning"`
	RangeText string      `json:"range_text"`
	Heads     []string    `json:"heads"`
	Rows      []stressRow `json:"rows"`
	Notes     []string    `json:"notes"`
	Gap       *gapJSON    `json:"gap"`
}

type pointFact struct {
	Move           string `json:"move"`
	PnL            string `json:"pnl"`
	AssignmentCash string `json:"assignment_cash"`
}

// latestResults is the book_risk rows of the newest of the last stressSessions sessions (ascending) that has any; a
// read error ends the search, so that older results never hide a failure.
func latestResults(ctx context.Context, r strategyresult.Reader, sessions []contracts.Day) ([]strategyresult.Row, error) {
	for i := len(sessions) - 1; i >= 0 && i >= len(sessions)-stressSessions; i-- {
		rows, err := r.Results(ctx, sessions[i], bookRiskStrategy)
		if err != nil || len(rows) > 0 {
			return rows, err
		}
	}
	return nil, nil
}

// stressBlock is nil without a reader; otherwise it shows the latestResults of sessions: one row per configured account and the household, in USD. A reader
// error, no rows or only unknown rows give the block a gap, never an error of Build.
func stressBlock(ctx context.Context, c Config, sessions []contracts.Day) *stressJSON {
	if c.StrategyResults == nil {
		return nil
	}
	b := &stressJSON{Title: titleStress, Meaning: meaningStress, RangeText: textStressRange,
		Heads: []string{headStressName, headStressLoss, headStressMove, headStressAssign, headStressRatio, headStressDay},
		Rows:  []stressRow{}, Notes: []string{}}
	rows, err := latestResults(ctx, c.StrategyResults, sessions)
	if err != nil {
		b.Gap = &gapJSON{Reason: "missing_input", Text: textStressReadFailed}
		return b
	}
	byKey := map[string]strategyresult.Row{}
	for _, r := range rows {
		byKey[r.Key] = r
	}
	var reasons, noBid []string
	for _, name := range append(slices.Clone(c.Aliases), householdKey) {
		r, found := byKey[name+":"+currency]
		if !found {
			continue
		}
		if row, ok := stressRowOf(name, r); ok {
			b.Rows = append(b.Rows, row)
			noBid = append(noBid, noBidOf(r)...)
			continue
		}
		if row, note, ok := partialRowOf(name, r); ok {
			b.Rows = append(b.Rows, row)
			b.Notes = append(b.Notes, note)
			noBid = append(noBid, noBidOf(r)...)
			continue
		}
		reasons = append(reasons, name+": "+unknownReasonOf(r))
	}
	if len(noBid) > 0 {
		slices.Sort(noBid)
		b.Notes = append(b.Notes, textStressNoBid+strings.Join(slices.Compact(noBid), textNameSep))
	}
	switch {
	case len(b.Rows) == 0 && len(reasons) == 0:
		b.Gap = &gapJSON{Reason: "no_data", Text: textStressNoData}
	case len(b.Rows) == 0:
		b.Gap = &gapJSON{Reason: "missing_input", Text: textStressUnknown + strings.Join(reasons, "; ")}
	default:
		for _, r := range reasons {
			b.Notes = append(b.Notes, textStressUnknown+r)
		}
	}
	return b
}

// noBidOf is the underlyings of a result that were counted at a conservative price for want of a bid.
func noBidOf(r strategyresult.Row) []string {
	var list []struct {
		Underlying string `json:"underlying"`
	}
	if json.Unmarshal([]byte(factsOf(r)["no_bid"]), &list) != nil {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, e.Underlying)
	}
	return out
}

func unknownReasonOf(r strategyresult.Row) string {
	facts := factsOf(r)
	reason := facts["unknown_reason"]
	if reason == "" {
		reason = facts["reason"]
	}
	if reason == "" {
		reason = "unknown"
	}
	if rs := []rune(reason); len(rs) > maxReasonRunes {
		reason = string(rs[:maxReasonRunes])
	}
	return reason
}

func factsOf(r strategyresult.Row) map[string]string {
	facts := map[string]string{}
	if err := json.Unmarshal([]byte(r.Facts), &facts); err != nil {
		return map[string]string{}
	}
	return facts
}

// stressRowOf is the row of one ok book_risk result; ok is false for an unknown result or an unreadable loss.
func stressRowOf(name string, r strategyresult.Row) (stressRow, bool) {
	if r.Status != "ok" {
		return stressRow{}, false
	}
	facts := factsOf(r)
	loss := facts["worst_loss_"+currency]
	cents, ok := roundCents(loss)
	if !ok {
		return stressRow{}, false
	}
	row := stressRow{Name: name, DataDay: string(r.SessionDay), Ladder: []stressPoint{},
		WorstLoss: stressMoney{Value: json.Number(cents), Text: moneyText(cents, currency)}}
	if cash, ok := roundCents(facts["assignment_cash"]); ok {
		row.AssignmentCash = &stressMoney{Value: json.Number(cash), Text: moneyText(cash, currency)}
	}
	var moves []string
	for _, k := range sortedKeys(facts) {
		class, isWorst := strings.CutPrefix(k, "worst_")
		if isWorst && !strings.HasPrefix(k, "worst_loss_") {
			var p pointFact
			if json.Unmarshal([]byte(facts[k]), &p) == nil {
				moves = append(moves, classText(class)+" "+percent(p.Move))
			}
		}
		if class, isLadder := strings.CutPrefix(k, "ladder_"); isLadder {
			row.Ladder = append(row.Ladder, ladderOf(class, facts[k])...)
		}
	}
	row.MoveText = strings.Join(moves, textTotalSeparator)
	row.ExcessRatioText = excessRatio(facts["equity_loss_vs_excess_liquidity"])
	return row, true
}

func ladderOf(class, text string) []stressPoint {
	var pts []pointFact
	if json.Unmarshal([]byte(text), &pts) != nil {
		return nil
	}
	out := make([]stressPoint, 0, len(pts))
	for _, p := range pts {
		pnl, _ := roundCents(p.PnL)
		cash, _ := roundCents(p.AssignmentCash)
		out = append(out, stressPoint{MoveText: classText(class) + " " + percent(p.Move),
			PnLText: moneyText(pnl, currency), AssignmentCashText: moneyText(cash, currency)})
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// classText is the Chinese name of a risk class; an unknown class is kept.
func classText(class string) string {
	switch class {
	case "equity":
		return classEquityZh
	case "broad_high":
		return classBroadHighZh
	case "broad_other":
		return classBroadOtherZh
	}
	return class
}

// percent writes a fraction text ("-0.20") as a percentage ("−20%") by moving the decimal point two places and
// dropping trailing zeros; an unreadable text is kept.
func percent(fraction string) string {
	m := decimalParts.FindStringSubmatch(fraction)
	if m == nil {
		return fraction
	}
	sign, whole, frac := m[1], m[2], m[3]+"00"
	head := strings.TrimLeft(whole+frac[:2], "0")
	if head == "" {
		head = "0"
	}
	out := head
	if rest := strings.TrimRight(frac[2:], "0"); rest != "" {
		out += "." + rest
	}
	if sign == "-" && out != "0" {
		sign = "−"
	} else {
		sign = ""
	}
	return sign + out + "%"
}

// excessRatio puts the worst loss next to the excess liquidity as the two stored numbers; the page divides nothing.
func excessRatio(fact string) string {
	var p struct {
		WorstLoss       string `json:"worst_loss"`
		ExcessLiquidity string `json:"excess_liquidity"`
	}
	if json.Unmarshal([]byte(fact), &p) != nil || p.WorstLoss == "" || p.ExcessLiquidity == "" {
		return ""
	}
	return fmt.Sprintf(textStressRatio, moneyText(p.WorstLoss, currency), moneyText(p.ExcessLiquidity, currency))
}

type excludedFact struct {
	Underlying string `json:"underlying"`
	Reason     string `json:"reason"`
}

// partialRowOf is the row of an unknown book_risk result that still has a ladder: the loss of the counted part (the
// worst point of each class) and a note naming the holdings left out with the reason. ok is false without a ladder.
func partialRowOf(name string, r strategyresult.Row) (stressRow, string, bool) {
	if r.Status != "unknown" {
		return stressRow{}, "", false
	}
	facts := factsOf(r)
	row := stressRow{Name: name + textPartialSuffix, DataDay: string(r.SessionDay), Ladder: []stressPoint{}}
	loss, haveLoss := decimal.Zero, false
	var moves []string
	for _, k := range sortedKeys(facts) {
		if class, ok := strings.CutPrefix(k, "ladder_"); ok {
			row.Ladder = append(row.Ladder, ladderOf(class, facts[k])...)
		}
		class, isWorst := strings.CutPrefix(k, "worst_")
		var p pointFact
		if !isWorst || json.Unmarshal([]byte(facts[k]), &p) != nil {
			continue
		}
		moves = append(moves, classText(class)+" "+percent(p.Move))
		if v, err := decimal.NewFromString(p.PnL); err == nil {
			loss = loss.Sub(v)
			haveLoss = true
		}
	}
	if len(row.Ladder) == 0 || !haveLoss {
		return stressRow{}, "", false
	}
	cents := loss.StringFixed(2)
	row.WorstLoss = stressMoney{Value: json.Number(cents), Text: fmt.Sprintf(textPartialLoss, moneyText(cents, currency))}
	if cash, ok := roundCents(facts["assignment_cash"]); ok {
		row.AssignmentCash = &stressMoney{Value: json.Number(cash), Text: moneyText(cash, currency)}
	}
	row.MoveText = strings.Join(moves, textTotalSeparator)
	return row, fmt.Sprintf(textPartialNote, name, excludedText(facts["excluded"], r)), true
}

// excludedText lists the left-out holdings grouped by reason, in the order of the reasons' first appearance.
func excludedText(fact string, r strategyresult.Row) string {
	var list []excludedFact
	if json.Unmarshal([]byte(fact), &list) != nil || len(list) == 0 {
		return unknownReasonOf(r)
	}
	var order []string
	byReason := map[string][]string{}
	for _, e := range list {
		if _, seen := byReason[e.Reason]; !seen {
			order = append(order, e.Reason)
		}
		if !slices.Contains(byReason[e.Reason], e.Underlying) {
			byReason[e.Reason] = append(byReason[e.Reason], e.Underlying)
		}
	}
	parts := make([]string, 0, len(order))
	for _, reason := range order {
		parts = append(parts, reasonText(reason)+textReasonColon+strings.Join(byReason[reason], textNameSep))
	}
	return strings.Join(parts, textExcludedSep)
}

func reasonText(reason string) string {
	switch reason {
	case "no_vol":
		return reasonNoVolZh
	case "not_in_ledger":
		return reasonNotInLedgerZh
	}
	return reason
}
