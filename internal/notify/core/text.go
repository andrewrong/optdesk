package core

import (
	"fmt"
	"sort"
	"strings"

	"github.com/andrewrong/optdesk/internal/store"
)

const (
	maxLines = 20
	maxBytes = 3500
)

func reason(r string) string {
	switch r {
	case "expired", "crashed_repeatedly", "preflight_failed", "window_passed", "outage", "retryable":
		return r
	}
	return "unknown"
}

// noAction says whether the scheduler resolves the reason itself: the day cannot be filled any more
// (window_passed, outage) or the key is run again by itself (retryable).
func noAction(r string) bool {
	return r == "window_passed" || r == "outage" || r == "retryable"
}

// datasetNames are the names the owner reads; a dataset that is not listed is shown by its id alone.
var datasetNames = map[string]string{
	"readings.reading":            "指标读数",
	"obs.price_bar":               "K线",
	"obs.option_open":             "美股期权开盘数据",
	"obs.option_open.jp":          "日股期权开盘数据",
	"obs.option_eod":              "美股期权收盘数据",
	"obs.option_eod_jp":           "日股期权收盘数据",
	"obs.option_eod_index":        "指数期权收盘数据",
	"candidates.option_candidate": "期权候选",
	"master.option_contract":      "期权合约",
	"master.option_contract.gap":  "期权合约补查",
	"master.option_list":          "期权列表",
	"obs.series_point":            "宏观序列（FRED）",
	"obs.fx_rate":                 "汇率",
	"account.capture":             "账户快照",
	"optionledger.flex_trade_row": "期权账本（Flex）",
	"obs.earnings_date":           "财报日期",
}

var reasonTexts = map[string]string{
	"expired":            "已过补取时限仍缺",
	"partial":            "只取到一部分",
	"crashed_repeatedly": "多次崩溃已停",
	"preflight_failed":   "启动前检查未通过",
	"window_passed":      "已过时限、无法再补",
	"outage":             "数据源停摆、无法再补",
	"retryable":          "会自动重试",
}

func action(r string) string {
	if noAction(r) {
		return "无需处理"
	}
	return "需要时可在任务控制台补跑"
}

// line prints the gap: what is missing (the job for a failed preflight), the day, the reason, the
// error line and what the owner can do.
func line(g store.Gap) string {
	what := g.DatasetID + " "
	if name, ok := datasetNames[g.DatasetID]; ok {
		what = name + "（" + g.DatasetID + "）" // the full-width bracket needs no space before the day
	}
	if g.Reason == "preflight_failed" {
		what = g.JobID + " "
	}
	why, ok := reasonTexts[g.Reason]
	if !ok {
		why = "原因未知"
	}
	t := fmt.Sprintf("%s%s：%s", what, g.Day, why)
	if g.ErrorLine != "" && g.Reason != "preflight_failed" {
		t += "；" + g.ErrorLine // stored redacted and cut by the runner (R-optdesk-190)
	}
	return t + "——" + action(g.Reason)
}

func sortGaps(gaps []store.Gap) {
	sort.SliceStable(gaps, func(i, j int) bool {
		a, b := gaps[i], gaps[j]
		if !a.FirstSeenAt.Equal(b.FirstSeenAt) {
			return a.FirstSeenAt.Before(b.FirstSeenAt)
		}
		if a.JobID != b.JobID {
			return a.JobID < b.JobID
		}
		return a.DatasetID < b.DatasetID
	})
}

// buildText is a pure function of the gaps: it sorts a copy, prints at most 20 gap lines and
// stays under 3500 bytes, and returns the text with the gaps printed in it.
func buildText(gaps []store.Gap) (string, []store.Gap) {
	s := append([]store.Gap(nil), gaps...)
	sortGaps(s)
	n := min(len(s), maxLines)
	for ; n > 1; n-- {
		if t := render(s, n); len(t) <= maxBytes {
			return t, s[:n]
		}
	}
	return render(s, n), s[:n]
}

func render(s []store.Gap, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "optdesk：%d 项数据没补齐", len(s))
	for _, g := range s[:n] {
		b.WriteString("\n")
		b.WriteString(line(g))
	}
	if m := len(s) - n; m > 0 {
		fmt.Fprintf(&b, "\n另有 %d 项", m)
	}
	return b.String()
}
