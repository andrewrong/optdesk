package macro_page

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	fl "github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/liquidity-view.md (Revision 3): the three rows of the liquidity block, written into
// page.macro_page.v4. The page only turns the two results into text; the split and the state are computed elsewhere.

// LiquidityViews is what ViewsFunc returns: the split of the weekly change of reserves and the tightness state,
// each with the error of reading its inputs (set: the row is a gap, the result is ignored).
type LiquidityViews struct {
	Flow     fl.Result
	FlowErr  error
	State    ls.Result
	StateErr error
}

// ViewsFunc computes both results for day, reading the series it needs from r (the reader Build was given).
type ViewsFunc func(ctx context.Context, r store.SeriesReader, day contracts.Day) LiquidityViews

// liquidityViewRow is one line of a row. DayText is DataDay as MM-DD; BarPct (0 to 100) is set only on a drain row.
type liquidityViewRow struct {
	Label   string  `json:"label"`
	Text    any     `json:"text"`
	DataDay *string `json:"data_day"`
	DayText *string `json:"day_text"`
	BarPct  *int    `json:"bar_pct"`
}

// liquidityView is one of the three rows. Headline is set on a drain row, Summary and StateWord on an available
// tightness row, RuleVersion likewise; Detail is the folded rule lines (never nil).
type liquidityView struct {
	Key         string             `json:"key"`
	Label       string             `json:"label"`
	Text        any                `json:"text"`
	Headline    *string            `json:"headline"`
	Summary     *string            `json:"summary"`
	StateWord   *string            `json:"state_word"`
	RuleVersion *string            `json:"rule_version"`
	Rows        []liquidityViewRow `json:"rows"`
	Detail      []string           `json:"detail"`
}

func gapView(key, label, reason, text string) liquidityView {
	return liquidityView{Key: key, Label: label, Text: gap{Reason: reason, Text: text}, Rows: []liquidityViewRow{}, Detail: []string{}}
}

// viewsOf turns the two results into the three rows; nothing is computed beyond rounding for display.
func viewsOf(v LiquidityViews) []liquidityView {
	return []liquidityView{levelView(v), drainView(v), tightnessView(v)}
}

func viewRow(label string, text any, day contracts.Day) liquidityViewRow {
	return liquidityViewRow{Label: label, Text: text, DataDay: dayPtr(day), DayText: monthDay(day)}
}

func monthDay(d contracts.Day) *string {
	if len(d) != len("2006-01-02") {
		return nil
	}
	s := string(d[5:])
	return &s
}

func mdText(d contracts.Day) string {
	if p := monthDay(d); p != nil {
		return *p
	}
	return string(d)
}

func levelView(v LiquidityViews) liquidityView {
	const key, label = "level", zhLevel
	if v.FlowErr != nil {
		return gapView(key, label, "missing_input", label+zhReadFailed)
	}
	f := v.Flow
	l := f.Levels
	if !f.Available || l.Reserves.Day == "" || !l.ONRRPOK || !l.BankAssetsOK || !l.ReservesOverAssetsOK {
		return gapView(key, label, "missing_input", label+zhInputMissing)
	}
	rows := []liquidityViewRow{
		viewRow(zhReserves, yiMoney(float64(l.Reserves.Value)), l.Reserves.Day),
		viewRow("ON RRP", yiMoney(float64(l.ONRRP.Value)), l.ONRRP.Day),
		viewRow(zhReservesRatio, fixed(l.ReservesOverAssets, 1)+"%", l.BankAssets.Day),
	}
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = r.Label + " " + r.Text.(string) + zhOpen + *r.DayText + zhClose
	}
	return liquidityView{Key: key, Label: label, Text: strings.Join(parts, zhSemi), Rows: rows, Detail: []string{}}
}

func drainView(v LiquidityViews) liquidityView {
	const key, label = "drain", zhDrain
	if v.FlowErr != nil {
		return gapView(key, label, "missing_input", label+zhReadFailed)
	}
	f := v.Flow
	if !f.Available {
		return gapView(key, label, "missing_input", label+zhSplitGap+flowWhy(f)+zhClose)
	}
	headline := zhWeekReserves + signedYi(f.ReserveChange)
	if len(f.Terms) > 0 {
		headline += zhComma + mdText(f.Terms[0].Prev.Day) + "→" + mdText(f.Terms[0].Cur.Day)
	}
	detail := []string{zhFormula + " " + f.FormulaVersion}
	if !f.Reliable {
		detail = append(detail, zhReliability+zhColon+zhUnreliable)
	}
	return liquidityView{Key: key, Label: label, Text: headline, Headline: &headline, Rows: drainRows(f.Terms), Detail: detail}
}

// drainRows lists the terms by absolute contribution, largest first; the other reverse repo and the residual are one
// row. bar_pct is the share of the largest absolute contribution, rounded to a whole percent.
func drainRows(terms []fl.Term) []liquidityViewRow {
	type item struct {
		label string
		value int64
		day   contracts.Day
	}
	var items []item
	other := item{label: zhOtherResidual}
	merged := false
	for _, t := range terms {
		if t.Series == "residual" || t.Series == "WLRRAL-WLRRAFOIAL" {
			other.value += t.Contribution
			if t.Cur.Day != "" {
				other.day = t.Cur.Day
			}
			merged = true
			continue
		}
		items = append(items, item{t.Name, t.Contribution, t.Cur.Day})
	}
	if merged {
		items = append(items, other)
	}
	slices.SortStableFunc(items, func(a, b item) int { return cmp.Compare(abs64(b.value), abs64(a.value)) })
	rows := make([]liquidityViewRow, 0, len(items))
	for _, it := range items {
		r := viewRow(it.label, signedYi(it.value), it.day)
		bar := 0
		if m := abs64(items[0].value); m > 0 {
			bar = int((abs64(it.value)*100 + m/2) / m)
		}
		r.BarPct = &bar
		rows = append(rows, r)
	}
	return rows
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func flowWhy(f fl.Result) string {
	if len(f.Gaps) == 0 {
		return f.Reason
	}
	g := f.Gaps[0]
	return g.Series + " " + g.Week + " " + g.Why
}

// yiMoney writes whole USD in Chinese units: yi rounded to an integer, wan-yi with two decimals from 10^12 up.
func yiMoney(v float64) string {
	if v >= 1e12 {
		return fixed(v/1e12, 2) + zhWanYiUSD
	}
	return fixed(math.Round(v/1e8), 0) + zhYiUSD
}

func signedYi(v int64) string {
	s := yiMoney(math.Abs(float64(v)))
	switch {
	case strings.HasPrefix(s, "0"+zhYiUSD):
		return s
	case v < 0:
		return "-" + s
	}
	return "+" + s
}

func tightnessView(v LiquidityViews) liquidityView {
	const key, label = "tightness", zhTight
	if v.StateErr != nil {
		return gapView(key, label, "missing_input", label+zhReadFailed)
	}
	s := v.State
	if s.State == ls.Unavailable || s.State == "" {
		return gapView(key, label, stateReason(s), label+zhUnavail+stateWhy(s)+zhClose)
	}
	word, rule := string(s.State), s.RuleVersion
	detail := make([]string, 0, len(s.Evidence))
	for _, e := range s.Evidence {
		detail = append(detail, evidenceLine(e))
	}
	if len(detail) > 200 {
		detail = detail[len(detail)-200:]
	}
	return liquidityView{Key: key, Label: label, Text: word, Summary: summaryOf(s.Evidence), StateWord: &word,
		RuleVersion: &rule, Rows: []liquidityViewRow{}, Detail: detail}
}

func evidenceLine(e ls.Evidence) string {
	fired := zhNotFired
	if e.Fired {
		fired = zhFired
	}
	line := evidenceRuleText(e.Rule) + " " + seriesText(e.Series) + " "
	if e.Day != "" {
		line += mdText(e.Day)
	}
	line += zhColon + unitValue(e.Series, e.Value) + zhThreshold + unitValue(e.Series, e.Threshold) + zhComma + fired
	if e.Note != "" {
		line += zhComma + e.Note
	}
	return line
}

// summaryOf is the one sentence under the state word, made of the evidence the rules already evaluated: the latest
// spread, the repo facility usage, the rules that fired and whether a rise is only calendar. Nil when there is none.
func summaryOf(ev []ls.Evidence) *string {
	var parts []string
	if p := spreadPart(ev); p != "" {
		parts = append(parts, p)
	}
	if p := srfPart(ev); p != "" {
		parts = append(parts, p)
	}
	fired, seasonal := firedRules(ev)
	switch {
	case len(fired) > 0:
		parts = append(parts, zhFiredRules+strings.Join(fired, zhListSep))
	case seasonal:
		parts = append(parts, zhSeasonal)
	}
	if len(parts) == 0 {
		return nil
	}
	out := strings.Join(parts, zhSemi) + zhPeriod
	return &out
}

func spreadPart(ev []ls.Evidence) string {
	var best *ls.Evidence
	for i := range ev {
		if ev[i].Rule != "spread_above" {
			continue
		}
		if best == nil || ev[i].Day >= best.Day {
			best = &ev[i]
		}
	}
	if best == nil {
		return ""
	}
	bp, err := strconv.ParseFloat(best.Value, 64)
	if err != nil {
		return ""
	}
	n := strings.TrimSuffix(fixed(math.Abs(bp), 1), ".0") + "bp"
	switch {
	case bp < 0:
		return zhSofrIorb + zhLower + n
	case bp > 0:
		return zhSofrIorb + zhHigher + n
	}
	return zhSofrIorb + zhLevelPar
}

func srfPart(ev []ls.Evidence) string {
	for _, e := range ev {
		if e.Rule != "srf_used" {
			continue
		}
		if !e.Fired {
			return zhSRFZero
		}
		if usd, err := strconv.ParseFloat(e.Value, 64); err == nil {
			return zhSRFUsed + " " + yiMoney(usd)
		}
		return zhSRFUsed
	}
	return ""
}

// firedRules lists the rules that fired, once each, apart from the repo usage (its own part) and the calendar
// rule; seasonal says that a calendar rise was seen and reverted.
func firedRules(ev []ls.Evidence) (names []string, seasonal bool) {
	for _, e := range ev {
		switch {
		case !e.Fired:
		case e.Rule == "calendar_seasonal":
			seasonal = true
		case e.Rule == "srf_used":
		default:
			text := ruleText(e.Rule)
			if text != "" && !slices.Contains(names, text) {
				names = append(names, text)
			}
		}
	}
	return names, seasonal
}

func stateReason(s ls.Result) string {
	if len(s.Gaps) > 0 && s.Gaps[0].Why == "stale" {
		return "stale_input"
	}
	return "missing_input"
}

func stateWhy(s ls.Result) string {
	if len(s.Gaps) == 0 {
		return zhNoInput
	}
	g := s.Gaps[0]
	if g.Why == "stale" {
		return g.Series + zhStaleLatest + string(g.Day)
	}
	return g.Series + zhMissing
}

// ruleText is the Chinese sentence of a liquidity rule id; empty for an id without one, which is then left out.
func ruleText(id string) string {
	switch id {
	case "spread_above":
		return zhRuleSpreadAbove
	case "spread_run_above":
		return zhRuleSpreadRun
	case "sofr_at_target_upper":
		return zhRuleSofrUpper
	case "dff_above_iorb":
		return zhRuleDffAbove
	case "srf_above":
		return zhRuleSrfAbove
	case "srf_calendar_above":
		return zhRuleSrfCalendar
	case "baseline_after_quarter_end":
		return zhRuleBaseline
	case "ample_sofr_below_iorb":
		return zhRuleAmpleSofr
	case "ample_rrp_positive":
		return zhRuleAmpleRRP
	case "ample_srf_zero":
		return zhRuleAmpleSRF
	}
	return ""
}
