package macro_page

import (
	"context"

	fl "github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/liquidity-view.md (Revision 2): the three rows of the liquidity block, written into
// page.macro_page.v3. The page only turns the two results into text; the split and the state are computed elsewhere.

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

// liquidityView is one of the three rows. StateWord and RuleVersion are set only on an available tightness row.
type liquidityView struct {
	Key         string         `json:"key"`
	Label       string         `json:"label"`
	Text        any            `json:"text"`
	StateWord   *string        `json:"state_word"`
	RuleVersion *string        `json:"rule_version"`
	Rows        []liquidityRow `json:"rows"`
}

func gapView(key, label, reason, text string) liquidityView {
	return liquidityView{Key: key, Label: label, Text: gap{Reason: reason, Text: text}, Rows: []liquidityRow{}}
}

// viewsOf turns the two results into the three rows; nothing is computed beyond rounding for display.
func viewsOf(v LiquidityViews) []liquidityView {
	return []liquidityView{levelView(v), drainView(v), tightnessView(v)}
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
	res, rrp, ratio := money(float64(l.Reserves.Value)), money(float64(l.ONRRP.Value)), pct(l.ReservesOverAssets)
	text := zhReservesSp + res + zhOpen + string(l.Reserves.Day) + zhOnRRPMid + rrp + zhOpen + string(l.ONRRP.Day) +
		zhRatioMid + ratio + zhOpen + string(l.BankAssets.Day) + zhEnd
	return liquidityView{Key: key, Label: label, Text: text, Rows: []liquidityRow{
		{Label: zhReserves, Text: res, DataDay: dayPtr(l.Reserves.Day)},
		{Label: "ON RRP", Text: rrp, DataDay: dayPtr(l.ONRRP.Day)},
		{Label: zhReservesRatio, Text: ratio, DataDay: dayPtr(l.BankAssets.Day)},
	}}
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
	rows := make([]liquidityRow, 0, len(f.Terms)+2)
	for _, t := range f.Terms {
		rows = append(rows, liquidityRow{Label: t.Name, Text: signedMoney(t.Contribution), DataDay: dayPtr(t.Cur.Day)})
	}
	rows = append(rows, liquidityRow{Label: zhFormula, Text: f.FormulaVersion})
	if !f.Reliable {
		rows = append(rows, liquidityRow{Label: zhReliability, Text: zhUnreliable})
	}
	return liquidityView{Key: key, Label: label, Text: f.Sentence, Rows: rows}
}

func flowWhy(f fl.Result) string {
	if len(f.Gaps) == 0 {
		return f.Reason
	}
	g := f.Gaps[0]
	return g.Series + " " + g.Week + " " + g.Why
}

func signedMoney(v int64) string {
	if v < 0 {
		return "-" + money(float64(-v))
	}
	return "+" + money(float64(v))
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
	rows := make([]liquidityRow, 0, len(s.Evidence))
	for _, e := range s.Evidence {
		fired := zhNotFired
		if e.Fired {
			fired = zhFired
		}
		text := e.Value + zhThreshold + e.Threshold + zhSemi + fired
		if e.Note != "" {
			text += zhSemi + e.Note
		}
		rows = append(rows, liquidityRow{Label: e.Rule + " " + e.Series, Text: text, DataDay: dayPtr(e.Day)})
	}
	return liquidityView{Key: key, Label: label, Text: word, StateWord: &word, RuleVersion: &rule, Rows: rows}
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
