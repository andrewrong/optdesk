package liquiditystate

import (
	"fmt"
	"strings"

	api "github.com/andrewrong/optdesk/internal/compute/liquiditystateapi"
)

// Report is the text of a result for `ot liquidity explain`: the rule version, the state, and
// one line per evaluated rule input (rule id, series, day, value, threshold, fired or not), or
// the unavailable series.
func Report(res api.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "松紧（规则版本 %s）\n状态: %s\n", res.RuleVersion, res.State)
	for _, g := range res.Gaps {
		if g.Why == "stale" {
			fmt.Fprintf(&b, "  %s 过期（最新 %s）\n", g.Series, g.Day)
			continue
		}
		fmt.Fprintf(&b, "  %s 缺失\n", g.Series)
	}
	if len(res.Evidence) > 0 {
		b.WriteString("规则输入（规则 序列 观测日 值 阈值 结果 备注）：\n")
	}
	for _, e := range res.Evidence {
		fired := "未触发"
		if e.Fired {
			fired = "触发"
		}
		fmt.Fprintf(&b, "  %s %s %s %s %s %s %s\n", e.Rule, e.Series, e.Day, e.Value, e.Threshold, fired, e.Note)
	}
	return b.String()
}
