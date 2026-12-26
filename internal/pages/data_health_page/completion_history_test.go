package data_health_page

import (
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// optionJobsOnly are the close pull alone.
func optionJobsOnly() []Job {
	return []Job{{ID: "option_eod", Kind: KindTodayOnly, Zone: "America/New_York", Calendar: "XNYS",
		Datasets: []string{"obs.option_eod"}}}
}

func dayLevel(c CategoryVM, day contracts.Day) string {
	for _, d := range c.Days {
		if d.Day == day {
			return d.Level
		}
	}
	return ""
}

func optionItem(subject string, day contracts.Day, state workitemapi.State, reply string) workitemapi.Item {
	return workitemapi.Item{DatasetID: "obs.option_eod", SubjectKey: subject, Day: day, State: state,
		SourceReply: reply}
}

// covers: A1
func TestMissingLedgerItemIsNeverDone(t *testing.T) {
	t.Parallel()
	cells := []coverage.Cell{
		{Day: "2026-12-22", Dataset: "obs.option_eod", Keys: 2, OK: 2},
		{Day: "2026-12-23", Dataset: "obs.option_eod", Keys: 2, OK: 2},
		{Day: completionDay, Dataset: "obs.option_eod", Keys: 2, OK: 2},
	}
	work := cWork{ // 12-22 has one of its two planned stocks, 12-23 none, 12-24 both
		optionItem("AAPL", "2026-12-22", workitemapi.StateDone, ""),
		optionItem("AAPL", completionDay, workitemapi.StateDone, ""),
		optionItem("INTC", completionDay, workitemapi.StateDone, ""),
	}

	vm := completionWith(t, optionJobsOnly(), cells, work, nil)

	c := categoryOf(t, vm, "options")
	want := map[contracts.Day]string{"2026-12-22": LevelDown, "2026-12-23": LevelDown, completionDay: LevelOK}
	for day, level := range want {
		if got := dayLevel(c, day); got != level {
			t.Errorf("%s is %q, want %q", day, got, level)
		}
	}
	if c.Done != 0 || len(c.Open) != 2 {
		t.Fatalf("done %d, open %+v", c.Done, c.Open)
	}
	for _, it := range c.Open {
		if it.Reason != "没有拉过" || it.Retryable {
			t.Errorf("open %+v", it)
		}
	}
}

// covers: A1
func TestMissingLedgerItemIsNeverDoneWithoutAPlanRecord(t *testing.T) {
	t.Parallel()
	// The scheduler was down on 12-23: no plan and no item of it.
	cells := []coverage.Cell{{Day: "2026-12-22", Dataset: "obs.option_eod", Keys: 1, OK: 1}}
	work := cWork{optionItem("AAPL", "2026-12-22", workitemapi.StateDone, "")}

	c := categoryOf(t, completionWith(t, optionJobsOnly(), cells, work, nil), "options")

	if got := dayLevel(c, "2026-12-23"); got != LevelDown || c.Done != 0 {
		t.Fatalf("12-23 is %q with %d done", got, c.Done)
	}
}

// covers: A3
func TestUnderShareDayShowsReceivedOfExpected(t *testing.T) {
	t.Parallel()
	work := cWork{
		optionItem("INTC", "2026-12-22", workitemapi.StateGivenUp, "补记：收到 4/118"),
		optionItem("OXY", "2026-12-22", workitemapi.StateGivenUp, "缺 82 张（收到 50/132）; broker: DeadlineExceeded"),
		optionItem("AAPL", "2026-12-22", workitemapi.StateGivenUp, "补记：no price of AAPL"),
		optionItem("COST", "2026-12-22", workitemapi.StateGivenUp, "补记：没有拉过"),
		optionItem("AMZN", "2026-12-22", workitemapi.StateGivenUp, "deadline 2026-12-22T21:00:00Z passed without the data"),
	}

	c := categoryOf(t, completionWith(t, optionJobsOnly(), nil, work, nil), "options")

	got := map[string]string{}
	for _, it := range c.Open {
		got[it.Subject] = it.Reason
	}
	want := map[string]string{"INTC": "收到了但不够：收到 4/118", "OXY": "收到了但不够：收到 50/132", "AAPL": "来源报错",
		"COST": "没有拉过", "AMZN": "没有拉过"}
	for subject, reason := range want {
		if got[subject] != reason {
			t.Errorf("%s: %q, want %q", subject, got[subject], reason)
		}
	}
	if level := dayLevel(c, "2026-12-22"); level != LevelDown {
		t.Errorf("12-22 is %q", level)
	}
}

// covers: A7
func TestWaitingOnSourceIsListedNotCounted(t *testing.T) {
	t.Parallel()
	asked := time.Date(2026, 12, 26, 6, 54, 0, 0, time.UTC)
	work := cWork{{DatasetID: "obs.fx_rate", SubjectKey: "USDJPY", Day: completionDay, State: workitemapi.StateRetry,
		NextTryAt: time.Date(2026, 12, 26, 10, 54, 0, 0, time.UTC), LastTryAt: asked, FirstNoneAt: asked}}

	vm := completionOf(t, nil, work, nil)

	c := categoryOf(t, vm, "prices")
	if len(c.Open) != 1 || c.Open[0].Reason != "来源还没给" || c.Open[0].NextTry != "12-26 10:54" || c.Open[0].Retryable {
		t.Fatalf("open %+v", c.Open)
	}
	if c.Done != c.Total || c.Level != LevelOK || c.Note != "都齐了" || vm.Headline != "今天的数据齐了" || vm.Done != vm.Total {
		t.Errorf("counted: %d of %d %s %q, block %q", c.Done, c.Total, c.Level, c.Note, vm.Headline)
	}
}
