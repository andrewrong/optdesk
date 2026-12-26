package data_health_page

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// completionNow is after the US close of Thursday 2026-12-24.
var completionNow = time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)

const completionDay = contracts.Day("2026-12-24")

type cWork []workitemapi.Item

func (w cWork) Unfinished(context.Context, contracts.Day) ([]workitemapi.Item, error) { return w, nil }

func (w cWork) Recorded(context.Context, contracts.Day) ([]workitemapi.Key, error) {
	out := []workitemapi.Key{}
	for _, it := range w {
		out = append(out, workitemapi.Key{DatasetID: it.DatasetID, SubjectKey: it.SubjectKey, Day: it.Day})
	}
	return out, nil
}

type cCov struct{ cells []coverage.Cell }

func (c cCov) Cells(context.Context, contracts.Day, contracts.Day) ([]coverage.Cell, error) {
	return c.cells, nil
}

func (cCov) Sessions(_ context.Context, cal string, _, _ contracts.Day) ([]coverage.Session, error) {
	out := []coverage.Session{}
	for _, d := range []contracts.Day{"2026-12-22", "2026-12-23", completionDay} {
		out = append(out, coverage.Session{Calendar: cal, Day: d, IsSession: true})
	}
	// Christmas is no session.
	return append(out, coverage.Session{Calendar: cal, Day: "2026-12-25"}), nil
}

func (cCov) NewestObservations(context.Context) ([]coverage.Newest, error) { return nil, nil }
func (cCov) Close() error                                                  { return nil }

type cRuns []runview.Row

func (r cRuns) RunsOn(_ context.Context, day contracts.Day) ([]runview.Row, error) {
	out := []runview.Row{}
	for _, x := range r {
		if x.SessionDay == day {
			out = append(out, x)
		}
	}
	return out, nil
}
func (cRuns) ReasonsOn(context.Context, contracts.Day) ([]runview.Reason, error) { return nil, nil }
func (cRuns) NotWired(context.Context) ([]runview.Reason, error)                 { return nil, nil }

// completionJobs are jobs of every category, a market instance among them.
func completionJobs() []Job {
	job := func(id, kind string, datasets ...string) Job {
		return Job{ID: id, Kind: kind, Zone: "America/New_York", Calendar: "XNYS", Datasets: datasets}
	}
	return []Job{
		job("fred_series", KindAnyDay, "obs.series_point"),
		job("macro_events", KindAnyDay, "obs.macro_event"),
		job("fundamentals", KindAnyDay, "obs.fundamental_fact"),
		job("earnings_refresh", KindAnyDay, "obs.earnings_date"),
		job("master_filings", KindAnyDay),
		job("calendar_hours_jp", KindTodayOnly, "master.session_hours_notice"),
		job("account_capture", KindTodayOnly, "account.capture"),
		job("position_marks", KindTodayOnly, "account.position_mark"),
		job("compute_figures", KindAnyDay, "readings.reading"),
		job("book_risk_jp", KindAnyDay, "strategy.result"),
		job("option_eod", KindTodayOnly, "obs.option_eod"),
		job("option_eod_jp", KindTodayOnly, "obs.option_eod_jp"),
		job("option_open", KindListedOnly, "obs.option_open"),
		job("bars_refresh", KindAnyDay, "obs.price_bar"),
		job("fx_refresh", KindAnyDay, "obs.fx_rate"),
	}
}

// completionOf builds the page and returns its completion block as the next reader gets it.
func completionOf(t *testing.T, cells []coverage.Cell, work cWork, runs cRuns) CompletionVM {
	t.Helper()
	return completionWith(t, completionJobs(), cells, work, runs)
}

// completionWith is completionOf over the given jobs.
func completionWith(t *testing.T, jobs []Job, cells []coverage.Cell, work cWork, runs cRuns) CompletionVM {
	t.Helper()
	b, err := Build(t.Context(), Input{Now: completionNow, Today: "2026-12-25", Cov: cCov{cells},
		Jobs: jobs, Work: work, OptionOpen: runs})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Completion *CompletionVM `json:"completion"`
	}
	if err := json.Unmarshal(b, &doc); err != nil || doc.Completion == nil {
		t.Fatalf("no completion block: %v %s", err, b)
	}
	return *doc.Completion
}

func categoryOf(t *testing.T, vm CompletionVM, key string) CategoryVM {
	t.Helper()
	for _, c := range vm.Categories {
		if c.Key == key {
			return c
		}
	}
	t.Fatalf("no category %s in %+v", key, vm.Categories)
	return CategoryVM{}
}

func TestCompletionSixCategoriesSum(t *testing.T) {
	t.Parallel()
	// covers: A1
	vm := completionOf(t, nil, nil, nil)
	want := map[string]int{"prices": 2, "options": 3, "macro": 2, "filings": 4, "account": 2, "compute": 2}
	total, done := 0, 0
	for key, n := range want {
		c := categoryOf(t, vm, key)
		if c.Total != n || c.Done != n {
			t.Errorf("%s: %d of %d, want %d", key, c.Done, c.Total, n)
		}
		total, done = total+c.Total, done+c.Done
	}
	if len(vm.Categories) != 6 || vm.Total != len(completionJobs()) || total != vm.Total || done != vm.Done {
		t.Fatalf("%d categories, block %d of %d, sum %d of %d", len(vm.Categories), vm.Done, vm.Total, done, total)
	}
}

func ledgerItem(dataset, subject string, state workitemapi.State, attempts int, next time.Time) workitemapi.Item {
	return workitemapi.Item{DatasetID: dataset, SubjectKey: subject, Day: completionDay,
		State: state, Attempts: attempts, NextTryAt: next}
}

// doneOn are done items of a subject on the days.
func doneOn(dataset, subject string, days ...contracts.Day) cWork {
	var out cWork
	for _, d := range days {
		out = append(out, workitemapi.Item{DatasetID: dataset, SubjectKey: subject, Day: d, State: workitemapi.StateDone})
	}
	return out
}

// checkOpenItems checks what each of the four open items says.
func checkOpenItems(t *testing.T, got map[string]OpenItem) {
	t.Helper()
	bars := got["bars_refresh sym:WDC"]
	if bars.Name != "日线 WDC" || bars.Day != completionDay || bars.Reason != "出错，等待重试" || bars.Attempts != 2 ||
		bars.NextTry != "12-25 06:00" || !bars.Retryable {
		t.Errorf("bars %+v", bars)
	}
	fx := got["fx_refresh USDJPY"]
	if fx.Reason != "来源报错" || fx.Attempts != 4 || fx.NextTry != "不会自动重试" || !fx.Retryable {
		t.Errorf("fx %+v", fx)
	}
	fund := got["fundamentals cik:0001996810"]
	if fund.Reason != "还没拉到" || fund.NextTry != "按计划时间" || !fund.Retryable {
		t.Errorf("fundamentals %+v", fund)
	}
	if eod := got["option_eod NET"]; eod.Reason != "来源报错" || eod.Attempts != 1 {
		t.Errorf("option %+v", eod)
	}
}

func TestCompletionListsOnlyOpenItems(t *testing.T) {
	t.Parallel()
	// covers: A3
	work := cWork{
		ledgerItem("obs.price_bar", "sym:WDC", workitemapi.StateRetry, 2, completionNow.Add(4*time.Hour)),
		ledgerItem("obs.fx_rate", "USDJPY", workitemapi.StateGivenUp, 4, time.Time{}),
		ledgerItem("obs.series_point", "T10YIE", workitemapi.StateDone, 0, time.Time{}),
		ledgerItem("obs.option_eod", "NET", workitemapi.StateGivenUp, 1, time.Time{}),
		ledgerItem("obs.option_eod", "WMT", workitemapi.StateDone, 0, time.Time{}),
	}
	work = append(work, doneOn("obs.option_eod", "WMT", "2026-12-22", "2026-12-23")...)
	cells := []coverage.Cell{
		{Day: completionDay, Dataset: "obs.fundamental_fact", Keys: 3, OK: 2, Missing: 1, MissingKeys: []string{"cik:0001996810"}},
		{Day: completionDay, Dataset: "obs.option_eod", Keys: 2, OK: 1, Partial: 1},
		{Day: completionDay, Dataset: "obs.earnings_date", Keys: 2, OK: 2},
	}
	runs := cRuns{
		{SessionDay: completionDay, Dataset: "obs.option_eod", Key: "NET", Status: "partial", Returned: 228, Usable: 100,
			ReasonCode: "partial", FinishedAt: completionNow},
		{SessionDay: completionDay, Dataset: "obs.option_eod", Key: "WMT", Status: "done", Returned: 295, Usable: 295,
			FinishedAt: completionNow},
	}
	vm := completionOf(t, cells, work, runs)
	got := map[string]OpenItem{}
	for _, c := range vm.Categories {
		for _, it := range c.Open {
			got[it.Job+" "+it.Subject] = it
		}
	}
	if len(got) != 4 {
		t.Fatalf("open items %+v", got)
	}
	checkOpenItems(t, got)
	prices := categoryOf(t, vm, "prices")
	if prices.Done != 0 || prices.Total != 2 || prices.Level != LevelDown || prices.Note != "2 项没完成" {
		t.Errorf("prices %+v", prices)
	}
	if macro := categoryOf(t, vm, "macro"); macro.Done != 2 || macro.Level != LevelOK || macro.Note != "都齐了" {
		t.Errorf("macro %+v", macro)
	}
	if vm.Done != vm.Total-4 || vm.Level != LevelDown || vm.Headline != "有 4 项数据没齐" {
		t.Errorf("block %d of %d %s %q", vm.Done, vm.Total, vm.Level, vm.Headline)
	}
	// the categories with a problem come first.
	if vm.Categories[0].Key != "prices" || vm.Categories[len(vm.Categories)-1].Level != LevelOK {
		t.Errorf("order %+v", vm.Categories)
	}
}

func TestCompletionCountsConfirmedNone(t *testing.T) {
	t.Parallel()
	// covers: A2
	waiting := ledgerItem("obs.series_point", "T10YIE", workitemapi.StateRetry, 0, completionNow.Add(4*time.Hour))
	waiting.FirstNoneAt, waiting.LastNoneAt = completionNow.Add(-time.Hour), completionNow.Add(-time.Hour)
	work := cWork{ledgerItem("obs.price_bar", "sym:WDC", workitemapi.StateConfirmedNone, 0, time.Time{}), waiting}
	cells := []coverage.Cell{
		// the source said there is none.
		{Day: completionDay, Dataset: "obs.earnings_date", Keys: 2, OK: 1, NoValue: 1},
		// asked before the source published it.
		{Day: completionDay, Dataset: "obs.macro_event", Keys: 1, Missing: 1, MissingKeys: []string{"retail_sales"}},
		// Christmas: no session.
		{Day: "2026-12-25", Dataset: "obs.fundamental_fact", Keys: 1, Missing: 1, MissingKeys: []string{"cik:0001996810"}},
	}
	runs := cRuns{{SessionDay: completionDay, Dataset: "obs.macro_event", Key: "retail_sales", Status: "done",
		ReasonCode: "empty_before_close", FinishedAt: completionNow}}
	vm := completionOf(t, cells, work, runs)
	for _, c := range vm.Categories {
		// The one still waiting for its source is listed and not counted.
		open := slices.DeleteFunc(slices.Clone(c.Open), func(it OpenItem) bool { return it.Reason == "来源还没给" })
		if len(open) != 0 || c.Done != c.Total || c.Level != LevelOK || worstDay(c) != LevelOK {
			t.Errorf("%s: %d of %d %s %+v %+v", c.Key, c.Done, c.Total, c.Level, c.Open, c.Days)
		}
	}
	if vm.Done != vm.Total || vm.Level != LevelOK || vm.Headline != "今天的数据齐了" {
		t.Fatalf("block %d of %d %s %q", vm.Done, vm.Total, vm.Level, vm.Headline)
	}
}

// ivJobs are completionJobs with the implied volatility job, which shares the readings dataset.
func ivJobs() []Job {
	return append(completionJobs(), Job{ID: "iv_history", Kind: KindAnyDay, Zone: "America/New_York",
		Calendar: "XNYS", Datasets: []string{"readings.reading"}})
}

func TestCompletionCountsConfirmedNoneImpliedVolatility(t *testing.T) {
	t.Parallel()
	// covers: A2
	const key = "market.iv_ibkr|underlying|AAPL"
	cells := []coverage.Cell{{Day: completionDay, Dataset: "readings.reading", Keys: 2, OK: 1, Missing: 1,
		MissingKeys: []string{key}}}
	for name, c := range map[string]struct {
		state workitemapi.State
		want  []string
	}{
		"confirmed without data": {workitemapi.StateConfirmedNone, nil},
		"waits for a retry":      {workitemapi.StateRetry, []string{"iv_history " + key}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			work := cWork{ledgerItem("readings.reading", key, c.state, 1, completionNow.Add(time.Hour))}
			vm := completionWith(t, ivJobs(), cells, work, nil)
			var got []string
			for _, cat := range vm.Categories {
				for _, it := range cat.Open {
					got = append(got, it.Job+" "+it.Subject)
				}
			}
			if !slices.Equal(got, c.want) || vm.Done != vm.Total-len(c.want) {
				t.Errorf("open %q, %d of %d, want %q", got, vm.Done, vm.Total, c.want)
			}
			if compute := categoryOf(t, vm, "compute"); compute.Level != LevelOK || worstDay(compute) != LevelOK {
				t.Errorf("compute %+v", compute)
			}
		})
	}
}

// worstDay is the worst level of the days of a category.
func worstDay(c CategoryVM) string {
	out := LevelOK
	for _, d := range c.Days {
		out = worse(out, d.Level)
	}
	return out
}

func TestCompletionCountsConfirmedNoneBeforeDueTime(t *testing.T) {
	t.Parallel()
	// covers: A2
	// completionNow is 21:00 of 12-24 in New York, before the slot of the job.
	jobs := completionJobs()
	for i := range jobs {
		if jobs[i].ID == "macro_events" {
			jobs[i].DueAt = "23:00"
		}
	}
	cells := []coverage.Cell{{Day: completionDay, Dataset: "obs.macro_event", Keys: 1, Missing: 1,
		MissingKeys: []string{"retail_sales"}}}
	macro := categoryOf(t, completionWith(t, jobs, cells, nil, nil), "macro")
	if len(macro.Open) != 0 || macro.Level != LevelOK || worstDay(macro) != LevelOK {
		t.Fatalf("macro %+v", macro)
	}
}

func TestCompletionListsOnlyOpenItemsBeyondNamedKeys(t *testing.T) {
	t.Parallel()
	// covers: A3
	// the ledger view names 20 of the 40 missing keys of a cell; one of the others is the implied volatility of the ledger.
	var keys []string
	for i := range 20 {
		keys = append(keys, fmt.Sprintf("market.hv30_own|underlying|S%02d", i))
	}
	cells := []coverage.Cell{{Day: completionDay, Dataset: "readings.reading", Keys: 50, OK: 10, Missing: 40,
		MissingKeys: keys}}
	work := cWork{ledgerItem("readings.reading", "market.iv_ibkr|underlying|AAPL", workitemapi.StateRetry, 1,
		completionNow.Add(time.Hour))}
	vm := completionWith(t, ivJobs(), cells, work, nil)
	compute := categoryOf(t, vm, "compute")
	if vm.Headline != "有 40 项数据没齐" || compute.Note != "39 项没完成" || len(compute.Open) != 21 {
		t.Fatalf("%q, %q, %d rows", vm.Headline, compute.Note, len(compute.Open))
	}
	rest := compute.Open[20]
	if rest.Name != "指标计算 另有 19 项" || rest.Subject != "" || rest.Retryable || rest.WhyNot == "" {
		t.Fatalf("rest %+v", rest)
	}
}

func TestCompletionListsOnlyOpenItemsBesideAnsweredEmptyKeys(t *testing.T) {
	t.Parallel()
	// covers: A3
	// 20 implied volatility keys were answered empty and are marked no_value, so none of them is among the missing.
	var keys []string
	var work cWork
	var runs cRuns
	for i := range 20 {
		keys = append(keys, fmt.Sprintf("market.hv30_own|underlying|S%02d", i))
		iv := fmt.Sprintf("market.iv_ibkr|underlying|S%02d", i)
		work = append(work, ledgerItem("readings.reading", iv, workitemapi.StateConfirmedNone, 0, time.Time{}))
		runs = append(runs, runview.Row{SessionDay: completionDay, Dataset: "readings.reading", Key: iv, Status: "done",
			Returned: 1, FinishedAt: completionNow})
	}
	cells := []coverage.Cell{{Day: completionDay, Dataset: "readings.reading", Keys: 70, OK: 10, NoValue: 20,
		Missing: 40, MissingKeys: keys}}
	vm := completionWith(t, ivJobs(), cells, work, runs)
	compute := categoryOf(t, vm, "compute")
	if vm.Headline != "有 40 项数据没齐" || compute.Note != "40 项没完成" || len(compute.Open) != 21 {
		t.Fatalf("%q, %q, %d rows", vm.Headline, compute.Note, len(compute.Open))
	}
	if rest := compute.Open[20]; rest.Name != "指标计算 另有 20 项" || rest.Count != 20 {
		t.Fatalf("rest %+v", rest)
	}
}

func TestCompletionListsOnlyOpenItemsBesideClosedKeys(t *testing.T) {
	t.Parallel()
	// covers: A3
	// 12 implied volatility keys were given up and marked no_value at the close, so the cell counts them expired or
	// partial and none of them is among the missing.
	for _, reason := range []string{"expired", "crashed_repeatedly", "partial"} {
		t.Run(reason, func(t *testing.T) {
			t.Parallel()
			var keys []string
			var work cWork
			var runs cRuns
			for i := range 20 {
				keys = append(keys, fmt.Sprintf("market.hv30_own|underlying|S%02d", i))
			}
			for i := range 12 {
				iv := fmt.Sprintf("market.iv_ibkr|underlying|S%02d", i)
				work = append(work, ledgerItem("readings.reading", iv, workitemapi.StateGivenUp, 3, time.Time{}))
				runs = append(runs, runview.Row{SessionDay: completionDay, Dataset: "readings.reading", Key: iv,
					Status: "done", ErrorCode: "retryable", ReasonCode: reason, FinishedAt: completionNow})
			}
			cell := coverage.Cell{Day: completionDay, Dataset: "readings.reading", Keys: 62, OK: 10, Missing: 40,
				MissingKeys: keys}
			if reason == "partial" {
				cell.Partial = 12
			} else {
				cell.Expired = 12
			}
			cells := []coverage.Cell{cell}
			vm := completionWith(t, ivJobs(), cells, work, runs)
			compute := categoryOf(t, vm, "compute")
			if vm.Headline != "有 52 项数据没齐" || compute.Note != "40 项没完成" || len(compute.Open) != 21 {
				t.Fatalf("%q, %q, %d rows", vm.Headline, compute.Note, len(compute.Open))
			}
			if rest := compute.Open[20]; rest.Name != "指标计算 另有 20 项" || rest.Count != 20 {
				t.Fatalf("rest %+v", rest)
			}
		})
	}
}

// A computed item of the ledger is a computation, not implied volatility, and is listed once also when the plan
// counts its key missing.
func TestCompletionListsOnlyOpenItemsComputed(t *testing.T) {
	t.Parallel()
	// covers: A3
	const key = "market.hv30_own|underlying|AAPL"
	work := cWork{ledgerItem("readings.reading", key, workitemapi.StateRetry, 2, completionNow.Add(4*time.Hour))}
	cells := []coverage.Cell{
		{Day: completionDay, Dataset: "readings.reading", Keys: 2, OK: 1, Missing: 1, MissingKeys: []string{key}},
	}
	vm := completionWith(t, ivJobs(), cells, work, nil)
	if open := categoryOf(t, vm, "options").Open; len(open) != 0 {
		t.Errorf("options %+v", open)
	}
	open := categoryOf(t, vm, "compute").Open
	if len(open) != 1 || open[0].Job != "compute_figures" || open[0].Name != "指标计算 AAPL" || open[0].Attempts != 2 {
		t.Fatalf("compute %+v", open)
	}
}
