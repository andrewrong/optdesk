package datacheck

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
)

// ownedExpected are the expected datasets the instance judges, ascending by dataset.
func (j *job) ownedExpected() []string {
	var out []string
	for _, e := range j.st.Expected {
		if j.scope == nil || j.scope.Takes(e.Calendar) && e.Calendar == j.scope.Calendar {
			out = append(out, e.Dataset)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// deliverReport builds the daily report of the market and day and sends it once: a day whose record says sent is
// not sent again; a failed send keeps the record unsent with the reason class and fails the run, so the runner
// retries it on a later tick.
func (j *job) deliverReport(ctx context.Context, day contracts.Day, runID int64) contracts.JobResult {
	rs := j.st.Report
	prev, found, err := rs.Log.Get(ctx, j.m.ID, day)
	if err != nil {
		return fail(contracts.Retryable, "report_log", err)
	}
	if found && prev.Sent {
		return j.markNoticed(ctx, runID)
	}
	text, err := j.reportText(ctx, day)
	if err != nil {
		return fail(contracts.Retryable, "report_build", err)
	}
	return j.send(ctx, day, runID, text, prev, found)
}

func (j *job) send(ctx context.Context, day contracts.Day, runID int64, text string, prev ReportRecord, found bool) contracts.JobResult {
	builtAt := j.clk.Now()
	if found {
		builtAt = prev.BuiltAt
	}
	if err := j.st.Announce.Announce(ctx, text); err != nil {
		return j.sendFailed(ctx, day, builtAt, err)
	}
	rec := ReportRecord{Market: j.m.ID, Day: day, BuiltAt: builtAt, Sent: true}
	if err := j.st.Report.Log.Put(ctx, rec); err != nil {
		return fail(contracts.Retryable, "report_log", err)
	}
	return j.markNoticed(ctx, runID)
}

func (j *job) markNoticed(ctx context.Context, runID int64) contracts.JobResult {
	if err := j.st.Out.MarkNoticed(ctx, runID); err != nil {
		return fail(contracts.Retryable, "mark_noticed", err)
	}
	return contracts.JobResult{}
}

// reportSection is a titled list of lines, shown at most max lines long.
type reportSection struct {
	title string
	lines []string
}

func (r reportSection) write(sb *strings.Builder, limit int) {
	if len(r.lines) == 0 {
		return
	}
	fmt.Fprintf(sb, "\n%s：", r.title)
	for i, l := range r.lines {
		if i == limit {
			fmt.Fprintf(sb, "\n  还有 %d 条未列出", len(r.lines)-limit)
			return
		}
		fmt.Fprintf(sb, "\n  %s", l)
	}
}

// percent is n of total as a whole percent, rounded half up; no rows gives 0.
func percent(n, total int) int {
	if total <= 0 {
		return 0
	}
	return (n*100 + total/2) / total
}

// jobLines says per expected dataset of the market whether its job succeeded, failed or did not run. A cell with
// every key ok is a success, a cell with no key but missing ones (or none at all) did not run, any other failed.
func jobLines(cells []coverage.Cell, owned []string, day contracts.Day) (lines []string, bad, total int) {
	byDS := map[string]coverage.Cell{}
	for _, c := range cells {
		if c.Day == day {
			byDS[c.Dataset] = c
		}
	}
	for _, ds := range owned {
		c, ok := byDS[ds]
		state := "失败"
		switch {
		case !ok || c.Keys == c.Missing:
			state = "未运行"
		case c.OK == c.Keys:
			state = "成功"
		}
		if state != "成功" {
			bad++
		}
		total++
		lines = append(lines, fmt.Sprintf("%s %s", ds, state))
	}
	return lines, bad, total
}

func missingLines(q []DatasetQuality) (bidAsk, price []string) {
	for _, d := range q {
		if d.Rows == 0 {
			bidAsk = append(bidAsk, d.Dataset+" 无数据")
			continue
		}
		bidAsk = append(bidAsk, fmt.Sprintf("%s %d%%（%d/%d）", d.Dataset, percent(d.BidAskMissing, d.Rows), d.BidAskMissing, d.Rows))
		price = append(price, fmt.Sprintf("%s %d%%（%d/%d）", d.Dataset, percent(d.PriceMissing, d.Rows), d.PriceMissing, d.Rows))
	}
	return bidAsk, price
}

// reportText is the report of the day: a header, then the sections, or one line when nothing is wrong.
func (j *job) reportText(ctx context.Context, day contracts.Day) (string, error) {
	cells, err := j.st.Cov.Cells(ctx, day, day)
	if err != nil {
		return "", fmt.Errorf("read cells: %w", err)
	}
	rs := j.st.Report
	q, err := rs.Quality.Quality(ctx, QualityQuery{
		Day: day, Currency: rs.Currency, ExpectedDataType: rs.ExpectedDataType, OldQuoteMinutes: j.m.Report.OldQuoteMinutes,
	})
	if err != nil {
		return "", fmt.Errorf("read quality: %w", err)
	}
	gaps, err := j.st.Probe.OpenGaps(ctx)
	if err != nil {
		return "", fmt.Errorf("read gaps: %w", err)
	}
	owned := j.ownedExpected()
	jobs, bad, total := jobLines(cells, owned, day)
	var gapLines []string
	for _, g := range gaps {
		if slices.Contains(owned, g.Dataset) {
			gapLines = append(gapLines, fmt.Sprintf("%s %s %s", g.Dataset, g.Day, g.JobID))
		}
	}
	anomalies := j.anomalies(q)
	head := fmt.Sprintf("数据日报 %s %s", rs.Label, day)
	if bad == 0 && len(anomalies) == 0 && len(gapLines) == 0 {
		return fmt.Sprintf("%s：无异常，采集任务 %d 个全部成功，未关缺口 0", head, total), nil
	}
	bidAsk, price := missingLines(q)
	limit := j.m.Report.MaxLines
	var sb strings.Builder
	sb.WriteString(head)
	for _, sec := range []reportSection{
		{"采集任务", jobs}, {"bid/ask 缺失", bidAsk}, {"股价缺失", price}, {"异常", anomalies}, {"未关缺口", gapLines},
	} {
		sec.write(&sb, limit)
	}
	return sb.String(), nil
}

// anomalies are the lines of the anomaly rules over the quality rows, thresholds from the manifest: bid/ask missing
// over the threshold, any stock price missing, quotes identical across the day's slots, batches that fell back to
// old data, rows received outside their slot window or on a later local day.
func (j *job) anomalies(q []DatasetQuality) []string {
	th := j.m.Report
	var out []string
	for _, d := range q {
		if d.Rows > 0 && d.BidAskMissing*100 > th.BidAskMissingPct*d.Rows {
			out = append(out, fmt.Sprintf("%s bid/ask 缺失 %d%%，超过 %d%%", d.Dataset, percent(d.BidAskMissing, d.Rows), th.BidAskMissingPct))
		}
		if d.PriceMissing > 0 {
			out = append(out, fmt.Sprintf("%s 股价缺失 %d 行", d.Dataset, d.PriceMissing))
		}
		if d.Instruments >= th.IdenticalMinInstrument && d.IdenticalInstruments*100 >= th.IdenticalPct*d.Instruments {
			out = append(out, fmt.Sprintf("%s 多时点报价相同 %d/%d", d.Dataset, d.IdenticalInstruments, d.Instruments))
		}
		batches, stale, rows := 0, 0, 0
		for _, b := range d.Batches {
			if b.Rows > 0 && b.Stale*100 >= th.StaleBatchPct*b.Rows {
				batches, stale, rows = batches+1, stale+b.Stale, rows+b.Rows
			}
		}
		if batches > 0 {
			out = append(out, fmt.Sprintf("%s 整批退回旧数据 %d 批（%d/%d）", d.Dataset, batches, stale, rows))
		}
		if d.Rows > 0 && d.OldRows > 0 && d.OldRows*100 >= th.OldQuotePct*d.Rows {
			out = append(out, fmt.Sprintf("%s 旧报价 %d/%d（event_ts 早于接收 %d 分钟以上）", d.Dataset, d.OldRows, d.Rows, th.OldQuoteMinutes))
		}
		if d.LateRows > 0 {
			out = append(out, fmt.Sprintf("%s 补跑超出窗口 %d 行", d.Dataset, d.LateRows))
		}
	}
	return out
}

// reasonSendFailed is the reason class kept for a report that was not delivered; the error text is not kept.
const reasonSendFailed = "send_failed"

// sendFailed keeps the report unsent with its reason class, logs the reason and fails the run so that it is retried.
func (j *job) sendFailed(ctx context.Context, day contracts.Day, builtAt time.Time, err error) contracts.JobResult {
	rec := ReportRecord{Market: j.m.ID, Day: day, BuiltAt: builtAt, Reason: reasonSendFailed}
	if perr := j.st.Report.Log.Put(ctx, rec); perr != nil {
		return fail(contracts.Retryable, "report_log", perr)
	}
	slog.Warn("datacheck: daily report not sent", "market", j.m.ID, "day", day, "reason", reasonSendFailed)
	return fail(contracts.Retryable, "announce", err)
}
