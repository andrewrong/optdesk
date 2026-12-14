package liquidityflow

import (
	"fmt"
	"io"
	"strings"
	"time"

	fl "github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
)

// Report is the text of ot liquidity explain: every input with series, day, value and stored time, each step with
// its arithmetic, the result, the formula version and the sentence.
func Report(in fl.Input, r fl.Result) string {
	var b strings.Builder
	w := &b
	fmt.Fprintf(w, "公式版本 %s；周三 %s → %s；金额单位 美元\n", r.FormulaVersion, in.Prev, in.Cur)
	fmt.Fprintln(w, "输入（序列 观测日 值 入库时间）：")
	for _, id := range fl.FlowSeries {
		printObs(w, "前周", in.PrevWeek, id)
		printObs(w, "本周", in.CurWeek, id)
	}
	for _, id := range []string{fl.RRPONTSYD, fl.TLAACBW027SBOG} {
		printObs(w, "水位", in.Levels, id)
	}
	if r.Available {
		printSteps(w, r)
	}
	fmt.Fprintln(w, r.Sentence)
	return b.String()
}

func printObs(w io.Writer, label string, wk fl.Week, id string) {
	o, ok := wk[id]
	if !ok {
		fmt.Fprintf(w, "  %s %s 缺失\n", label, id)
		return
	}
	fmt.Fprintf(w, "  %s %s %s %d %s\n", label, id, o.Day, o.Value, o.IngestedAt.Format(time.RFC3339))
}

func printSteps(w io.Writer, r fl.Result) {
	fmt.Fprintln(w, "算式（本周值 - 前周值，乘符号）：")
	for _, t := range r.Terms {
		if t.Series == "residual" {
			fmt.Fprintf(w, "  %s = Δ准备金 - 各项之和 = %d\n", t.Name, t.Contribution)
			continue
		}
		fmt.Fprintf(w, "  %s %s = %+d × (%d - %d) = %d\n", t.Name, t.Series, t.Sign, t.Cur.Value, t.Prev.Value, t.Contribution)
	}
	fmt.Fprintf(w, "Δ准备金 WRBWFRBL = %d；残差 %d；残差上限比例 %.0f%%；", r.ReserveChange, r.Residual, r.MaxResidualRatio*100)
	if r.Reliable {
		fmt.Fprintln(w, "拆分可靠")
	} else {
		fmt.Fprintln(w, "拆分不可靠")
	}
	fmt.Fprintf(w, "水位：准备金 %d（%s）", r.Levels.Reserves.Value, r.Levels.Reserves.Day)
	if r.Levels.ONRRPOK {
		fmt.Fprintf(w, "；ON RRP %d（%s）", r.Levels.ONRRP.Value, r.Levels.ONRRP.Day)
	}
	if r.Levels.ReservesOverAssetsOK {
		fmt.Fprintf(w, "；准备金/银行总资产 %.2f%%（总资产观测日 %s）", r.Levels.ReservesOverAssets, r.Levels.BankAssets.Day)
	}
	fmt.Fprintln(w)
}
