package data_health_page

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// sampleRuns are the captured runs of 2026-12-24, one of each result, in the order RunsOn gives them.
func sampleRuns(t *testing.T) cRuns {
	t.Helper()
	b, err := os.ReadFile("testdata/capture_runs_1224.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out cRuns
	for _, line := range strings.Split(strings.TrimRight(string(b), "\n"), "\n")[1:] {
		f := strings.Split(line, "\t")
		returned, err1 := strconv.Atoi(f[4])
		usable, err2 := strconv.Atoi(f[5])
		at, err3 := time.Parse("2006-01-02 15:04:05.999999-07", f[8])
		if err := cmp.Or(err1, err2, err3); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		out = append(out, runview.Row{Dataset: f[0], Key: f[1], SessionDay: contracts.Day(f[2]), Status: f[3],
			Returned: returned, Usable: usable, ErrorCode: f[6], ReasonCode: f[7], FinishedAt: at})
	}
	slices.SortStableFunc(out, func(a, b runview.Row) int {
		return cmp.Or(cmp.Compare(a.Dataset+" "+a.Key, b.Dataset+" "+b.Key), a.FinishedAt.Compare(b.FinishedAt))
	})
	return out
}

func TestCompletionReadsCapturedRuns(t *testing.T) {
	// covers: A3
	t.Parallel()
	cells := []coverage.Cell{
		{Day: completionDay, Dataset: "candidates.option_candidate", Keys: 3, OK: 1, Missing: 2,
			MissingKeys: []string{"cik:0001801368", "cik:0001996810"}},
		{Day: completionDay, Dataset: "obs.option_eod", Keys: 2, OK: 1, Partial: 1},
		{Day: completionDay, Dataset: "obs.quote_snapshot", Keys: 2, OK: 1, NoValue: 1, MissedKeys: []string{"0945"}},
	}
	jobs := []Job{
		{ID: "option_candidates", Kind: KindAnyDay, Calendar: "XNYS", Datasets: []string{"candidates.option_candidate"}},
		{ID: "option_eod", Kind: KindAnyDay, Calendar: "XNYS", Datasets: []string{"obs.option_eod"}},
		{ID: "quote_snapshot", Kind: KindTodayOnly, Zone: "America/New_York", Calendar: "XNYS",
			Datasets: []string{"obs.quote_snapshot"}},
	}
	work := cWork{ledgerItem("obs.option_eod", "NET", workitemapi.StateGivenUp, 1, time.Time{}),
		ledgerItem("obs.option_eod", "WMT", workitemapi.StateDone, 0, time.Time{})}
	work = append(work, doneOn("obs.option_eod", "WMT", "2026-12-22", "2026-12-23")...)
	for _, slot := range []string{"0945", "1530"} {
		work = append(work, doneOn("obs.quote_snapshot", slot, "2026-12-22", "2026-12-23", completionDay)...)
	}
	c, err := CompletionOf(t.Context(), Input{Now: completionNow, Today: "2026-12-25", Cov: cCov{cells}, Jobs: jobs,
		Work:       work,
		OptionOpen: sampleRuns(t)})
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, cat := range c.Block.Categories {
		for _, it := range cat.Open {
			got = append(got, it.Job+" "+it.Subject+" "+it.Reason+" "+strconv.FormatBool(it.Retryable))
		}
	}
	slices.Sort(got)
	// cik:0001996810 was asked before the source published (its newest run), so it is done. The option items are
	// those of the work ledger alone: the cells of their datasets say nothing.
	want := []string{
		"option_candidates cik:0001801368 在等上游数据 false",
		"option_eod NET 来源报错 true",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("open %q, want %q", got, want)
	}
}

func TestCompletionCountsRepeatPulls(t *testing.T) {
	t.Parallel()
	run := func(usable int) runview.Row {
		return runview.Row{SessionDay: "2026-12-25", Dataset: "obs.fx_rate", Key: "USDJPY", Status: "done", Usable: usable}
	}
	// the empty run before the first value is a retry, the two runs after it are repeats.
	vm := completionOf(t, nil, nil, cRuns{run(0), run(1), run(1), run(0)})
	if vm.RepeatPulls != 2 {
		t.Fatalf("repeat pulls %d", vm.RepeatPulls)
	}
}
