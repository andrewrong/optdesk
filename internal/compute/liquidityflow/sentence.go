package liquidityflow

import (
	"fmt"
	"strings"

	"github.com/andrewrong/optdesk/internal/compute/liquidityflowapi"
)

// yi formats whole USD as 亿美元 with two decimals; a display only, never read back.
func yi(v int64) string { return fmt.Sprintf("%.2f", float64(v)/1e8) }

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// sentence is the one Chinese line of the split. Assets are named first with their direction.
func sentence(r liquidityflowapi.Result) string {
	dir := "增加"
	if r.ReserveChange < 0 {
		dir = "减少"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "本周（%s→%s）准备金%s%s亿美元：", r.Terms[0].Prev.Day, r.Terms[0].Cur.Day, dir, yi(abs(r.ReserveChange)))
	for i, t := range r.Terms {
		if i > 0 {
			b.WriteString("；")
		}
		b.WriteString(termText(t))
	}
	b.WriteString("。")
	if !r.Reliable {
		b.WriteString("残差偏大，拆分不可靠。")
	}
	return b.String()
}

func termText(t liquidityflowapi.Term) string {
	switch {
	case t.Series == liquidityflowapi.WALCL && t.Contribution > 0:
		return fmt.Sprintf("美联储资产增加%s亿美元（放水）", yi(t.Contribution))
	case t.Series == liquidityflowapi.WALCL && t.Contribution < 0:
		return fmt.Sprintf("美联储资产减少%s亿美元（缩表）", yi(-t.Contribution))
	case t.Contribution >= 0:
		return fmt.Sprintf("%s贡献+%s亿美元", t.Name, yi(t.Contribution))
	default:
		return fmt.Sprintf("%s贡献-%s亿美元", t.Name, yi(-t.Contribution))
	}
}
