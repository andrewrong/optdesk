package liquidityflow

import (
	"fmt"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const dayLayout = "2006-01-02"

// adjacentWednesdays tells whether prev is a Wednesday and cur is the Wednesday seven days later.
func adjacentWednesdays(prev, cur contracts.Day) bool {
	p, err := time.Parse(dayLayout, string(prev))
	if err != nil || p.Weekday() != time.Wednesday {
		return false
	}
	c, err := time.Parse(dayLayout, string(cur))
	return err == nil && c.Equal(p.AddDate(0, 0, 7))
}

// gaps lists, in FlowSeries order, the inputs that are absent or on another day than the week's.
func gaps(in liquidityflowapi.Input) []liquidityflowapi.Gap {
	var out []liquidityflowapi.Gap
	for _, s := range liquidityflowapi.FlowSeries {
		out = appendGap(out, s, "prev", in.PrevWeek, in.Prev)
		out = appendGap(out, s, "cur", in.CurWeek, in.Cur)
	}
	return out
}

func appendGap(out []liquidityflowapi.Gap, series, which string, w liquidityflowapi.Week, day contracts.Day) []liquidityflowapi.Gap {
	o, ok := w[series]
	switch {
	case !ok:
		return append(out, liquidityflowapi.Gap{Series: series, Week: which, Why: "missing"})
	case o.Day != day:
		return append(out, liquidityflowapi.Gap{Series: series, Week: which, Why: "day_mismatch"})
	}
	return out
}

// unavailable is the result of a split that cannot be made; the sentence names every series at fault.
func unavailable(reason string, g []liquidityflowapi.Gap) liquidityflowapi.Result {
	r := liquidityflowapi.Result{FormulaVersion: liquidityflowapi.FormulaVersion, Reason: reason, Gaps: g}
	if reason == "not_adjacent_wednesdays" {
		r.Sentence = "拆分不可用：输入的两个日期不是相邻的周三。"
		return r
	}
	parts := make([]string, len(g))
	for i, x := range g {
		parts[i] = fmt.Sprintf("%s（%s周，%s）", x.Series, map[string]string{"prev": "前", "cur": "本"}[x.Week],
			map[string]string{"missing": "缺失", "day_mismatch": "观测日不符"}[x.Why])
	}
	r.Sentence = "拆分不可用：" + strings.Join(parts, "、") + "。"
	return r
}
