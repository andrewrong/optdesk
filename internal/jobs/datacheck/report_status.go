package datacheck

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ReportUnsentAfter is how long a report may stay unsent before the next morning report names it.
const ReportUnsentAfter = 2 * time.Hour

// MarketLabel is the name of a market in the report, by calendar; the calendar itself for one it does not know.
func MarketLabel(calendar string) string {
	switch calendar {
	case calUS:
		return "美股"
	case calJP:
		return "日股"
	}
	return calendar
}

// ReportStatusLines are the lines of the data health page, one per market: the day of its last report, its state
// (已发出 or 未发出) and, when unsent, the reason class.
func ReportStatusLines(recs []ReportRecord) []string {
	last := map[string]ReportRecord{}
	for _, r := range recs {
		if cur, ok := last[r.Market]; !ok || r.Day > cur.Day {
			last[r.Market] = r
		}
	}
	markets := make([]string, 0, len(last))
	for m := range last {
		markets = append(markets, m)
	}
	sort.Strings(markets)
	out := make([]string, 0, len(markets))
	for _, m := range markets {
		r := last[m]
		if r.Sent {
			out = append(out, fmt.Sprintf("%s %s：已发出", m, r.Day))
			continue
		}
		out = append(out, fmt.Sprintf("%s %s：未发出（%s）", m, r.Day, r.Reason))
	}
	return out
}

// ReportMorningLine is the line the morning report adds for the reports still unsent more than ReportUnsentAfter
// after they were built; empty when there is none.
func ReportMorningLine(recs []ReportRecord, now time.Time) string {
	var parts []string
	for _, r := range recs {
		if !r.Sent && now.Sub(r.BuiltAt) > ReportUnsentAfter {
			parts = append(parts, fmt.Sprintf("%s %s（%s）", r.Market, r.Day, r.Reason))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "数据日报未发出：" + strings.Join(parts, "；")
}
