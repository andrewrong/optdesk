package today_page

import (
	"context"
	"fmt"
	"math"

	ls "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

// block runs the provider of one block; the reason is what the block says instead of its content.
func block[T any](ctx context.Context, provider func(context.Context) (T, error)) (T, string) {
	var zero T
	if provider == nil {
		return zero, textNoSource
	}
	v, err := provider(ctx)
	if err != nil {
		return zero, textReadFailed
	}
	return v, ""
}

func environment(m Macro, reason string) environmentVM {
	out := environmentVM{Title: titleEnvironment, Reason: reason, Rows: []envRowVM{},
		Link: linkVM{linkMarket, pathMarket}}
	if reason != "" {
		return out
	}
	out.Rows = []envRowVM{treasuryRow(m.Treasury), spreadRow(m), vixRow(m.Vix), sp500Row(m.SP500), overnightRow(m.Overnight)}
	out.Sentence = envSentence(out.Rows)
	return out
}

func envSentence(rows []envRowVM) string {
	names := map[string][]string{}
	for _, r := range rows {
		names[r.Effect] = append(names[r.Effect], r.Label)
	}
	help, hurt := joinNames(names[effectHelp]), joinNames(names[effectHurt])
	switch {
	case help != "" && hurt != "":
		return fmt.Sprintf(envBoth, help, hurt)
	case help != "":
		return fmt.Sprintf(envHelpOnly, help)
	case hurt != "":
		return fmt.Sprintf(envHurtOnly, hurt)
	}
	return envNeither
}

func emptyRow(key, label string) envRowVM {
	return envRowVM{Key: key, Label: label, Value: textNoData, Effect: effectFlat}
}

// moveEffect is the effect of a yield or spread: a rise from line on hurts, a fall from line on helps.
func moveEffect(change, line float64) string {
	switch c := round4(change); {
	case c >= line:
		return effectHurt
	case c <= -line:
		return effectHelp
	}
	return effectFlat
}

func treasuryRow(m *Move) envRowVM {
	if m == nil {
		return emptyRow("treasury", labelTreasury)
	}
	return envRowVM{Key: "treasury", Label: labelTreasury, Value: fmt.Sprintf("%.2f%%", m.Level),
		Change: fmt.Sprintf(changeWeek, signed(m.Change, 2)), Effect: moveEffect(m.Change, treasuryMove), Text: textTreasury}
}

func spreadRow(all Macro) envRowVM {
	m := all.HighYield
	if m == nil {
		return emptyRow("high_yield", labelSpread)
	}
	text := spreadPlain
	if r := all.HighYieldRank; r != nil && len(all.HighYieldSince) >= 4 {
		year := string(all.HighYieldSince[:4])
		if *r < 50 {
			text = fmt.Sprintf(spreadEasy, year, 100-*r)
		} else {
			text = fmt.Sprintf(spreadHard, year, *r)
		}
	}
	return envRowVM{Key: "high_yield", Label: labelSpread, Value: fmt.Sprintf("%.2f%%", m.Level),
		Change: fmt.Sprintf(changeWeek, signed(m.Change, 2)), Effect: moveEffect(m.Change, spreadMove), Text: text}
}

func vixRow(v *Vix) envRowVM {
	if v == nil {
		return emptyRow("vix", labelVix)
	}
	row := envRowVM{Key: "vix", Label: labelVix, Value: fmt.Sprintf("%.1f", v.Level), Change: fmt.Sprintf(changeVix, v.Ratio),
		Effect: effectFlat, Text: vixCalm}
	if round4(v.Ratio) > vixInverted {
		row.Effect, row.Text = effectHurt, vixFear
	}
	return row
}

func sp500Row(s *SP500) envRowVM {
	if s == nil {
		return emptyRow("sp500", labelSP500)
	}
	row := envRowVM{Key: "sp500", Label: labelSP500, Value: valueAtHigh, Change: fmt.Sprintf(changeHigh, dayText(s.HighDay)),
		Effect: effectFlat, Text: textSP500}
	if s.Below <= -0.05 {
		row.Value = fmt.Sprintf(valueBelow, -s.Below)
	}
	if s.VsMean200 != nil && math.Abs(*s.VsMean200) < nearMean {
		row.Text += textAtMean
	}
	return row
}

func overnightRow(o *Overnight) envRowVM {
	if o == nil {
		return emptyRow("overnight", labelOvernight)
	}
	side := overIORBHigh
	if o.OverIORB < 0 {
		side = overIORBLow
	}
	row := envRowVM{Key: "overnight", Label: labelOvernight, Value: fmt.Sprintf("%.2f%%", o.Rate),
		Change: fmt.Sprintf(changeOverIORB, side, math.Abs(o.OverIORB)), Effect: effectFlat, Text: overnightNoRule}
	switch o.State {
	case ls.Ample:
		row.Effect, row.Text = effectHelp, overnightAmple
	case ls.Normal:
		row.Text = overnightNormal
	case ls.SomewhatTight, ls.Tight:
		row.Effect, row.Text = effectHurt, overnightTight
	case ls.Unavailable:
	}
	return row
}
