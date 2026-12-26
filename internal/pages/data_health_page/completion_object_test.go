package data_health_page

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/runview"
)

func openSubjects(c CategoryVM) []string {
	out := []string{}
	for _, it := range c.Open {
		out = append(out, it.Job+" "+it.Subject)
	}
	slices.Sort(out)
	return out
}

// covers: A1
func TestMissingLedgerItemIsNeverDoneBehindOtherAccounts(t *testing.T) {
	t.Parallel()
	jobs := []Job{
		{ID: "account_capture", Kind: KindTodayOnly, Zone: "America/New_York", Calendar: "XNYS", Datasets: []string{"account.capture"}},
		{ID: "statement_capture", Kind: KindAnyDay, Zone: "America/New_York", Calendar: "XNYS", Datasets: []string{"account.capture"}},
	}
	// The plan is daily and flex; the ledger has the statement of three accounts and no snapshot.
	cells := []coverage.Cell{{Day: completionDay, Dataset: "account.capture", Keys: 2, OK: 1, Missing: 1,
		MissingKeys: []string{"daily"}}}
	var work cWork
	for _, alias := range []string{"mine", "wife", "joint"} {
		work = append(work, doneOn("account.capture", alias, completionDay)...)
	}

	c := categoryOf(t, completionWith(t, jobs, cells, work, nil), "account")

	if got := openSubjects(c); !slices.Equal(got, []string{"account_capture daily"}) {
		t.Fatalf("open %v", got)
	}
	if dayLevel(c, completionDay) == LevelOK || c.Done != 1 {
		t.Errorf("12-24 is %q with %d done", dayLevel(c, completionDay), c.Done)
	}
}

// covers: A1
func TestMissingLedgerItemIsNeverDoneForAStoredValueDataset(t *testing.T) {
	t.Parallel()
	// sym:AAPL has its value and no item, which is done; the coverage says sym:WDC is missing.
	cells := []coverage.Cell{{Day: completionDay, Dataset: "obs.price_bar", Keys: 2, OK: 1, Missing: 1,
		MissingKeys: []string{"sym:WDC"}}}

	c := categoryOf(t, completionOf(t, cells, nil, nil), "prices")

	if got := openSubjects(c); !slices.Equal(got, []string{"bars_refresh sym:WDC"}) {
		t.Fatalf("open %v", got)
	}
	if dayLevel(c, completionDay) == LevelOK || c.Done != c.Total-1 {
		t.Errorf("12-24 is %q with %d of %d done", dayLevel(c, completionDay), c.Done, c.Total)
	}
}

// openPullPage is the page of the open pull at completionNow, 21:00 New York on 12-24, its window ending at end.
func openPullPage(t *testing.T, end time.Time, cells []coverage.Cell, days ...contracts.Day) CategoryVM {
	t.Helper()
	jobs := []Job{{ID: "option_open", Kind: KindListedOnly, Zone: "America/New_York", Calendar: "XNYS",
		Datasets: []string{"obs.option_open"}}}
	work := doneOn("obs.option_open", "INTC", days...)
	b, err := Build(t.Context(), Input{Now: completionNow, Today: "2026-12-25", Cov: cCov{cells}, Jobs: jobs,
		Work: work, OptionOpen: cRuns(nil),
		WindowEnd: func(_ context.Context, _ string, day contracts.Day, _ string) (time.Time, bool) {
			return end, day == completionDay
		}})
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Completion CompletionVM `json:"completion"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return categoryOf(t, doc.Completion, "options")
}

// covers: A6
func TestSessionMissedWhileDownIsRecordedOnceItsWindowPassed(t *testing.T) {
	t.Parallel()
	planned := []coverage.Cell{{Day: completionDay, Dataset: "obs.option_open", Keys: 2, Missing: 2,
		MissingKeys: []string{"AAPL", "INTC"}}}
	passed, ahead := completionNow.Add(-time.Hour), completionNow.Add(time.Hour)
	for name, tc := range map[string]struct {
		end           time.Time
		cells         []coverage.Cell
		level, reason string
	}{
		"window passed":            {passed, planned, LevelDown, "没有拉过"},
		"window ahead":             {ahead, planned, LevelWarn, "等待拉取"},
		"window passed, no record": {passed, nil, LevelDown, "没有拉过"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// Without a record of the day the ledger has no item of it either: the scheduler was not there.
			days := []contracts.Day{"2026-12-22", "2026-12-23"}
			if tc.cells != nil {
				days = append(days, completionDay)
			}
			c := openPullPage(t, tc.end, tc.cells, days...)
			if got := dayLevel(c, completionDay); got != tc.level {
				t.Errorf("12-24 is %q, want %q", got, tc.level)
			}
			if len(c.Open) != 1 || c.Open[0].Reason != tc.reason {
				t.Fatalf("open %+v", c.Open)
			}
		})
	}
}

// The shape of production on 12-23: the coverage names the series without a value, the ledger has no item of them
// until the maximum publish lag has passed, and their runs found nothing published yet.
// covers: A7
func TestWaitingOnSourceIsListedNotCountedWithoutAnItem(t *testing.T) {
	t.Parallel()
	const day = contracts.Day("2026-12-23")
	asked := func(key, status, reason, errorCode string, usable int) runview.Row {
		return runview.Row{SessionDay: day, Dataset: "obs.series_point", Key: key, Status: status,
			ReasonCode: reason, ErrorCode: errorCode, Usable: usable, FinishedAt: completionNow.Add(-time.Hour)}
	}
	early := []runview.Row{
		asked("DFF", "done", "empty_before_close", "", 0),
		asked("DFF", "done", "empty_before_close", "", 0),
		asked("DGS10", "done", "early", "", 0),
	}
	cell := func(missing int, named ...string) []coverage.Cell {
		return []coverage.Cell{{Day: day, Dataset: "obs.series_point", Keys: missing + 1, OK: 1,
			Missing: missing, MissingKeys: named}}
	}

	t.Run("not published", func(t *testing.T) {
		t.Parallel()
		// The second case of the coverage: it counts a key it does not name.
		for name, cells := range map[string][]coverage.Cell{"named": cell(2, "DFF", "DGS10"), "counted": cell(2, "DFF")} {
			c := categoryOf(t, completionOf(t, cells, nil, early), "macro")
			if dayLevel(c, day) != LevelOK || c.Done != c.Total || c.Note != zhNoteDone {
				t.Errorf("%s: 12-23 is %q with %d of %d done, %q", name, dayLevel(c, day), c.Done, c.Total, c.Note)
			}
			if got := openSubjects(c); !slices.Equal(got, []string{"fred_series DFF", "fred_series DGS10"}) {
				t.Fatalf("%s: open %v", name, got)
			}
			for _, it := range c.Open {
				if it.Reason != "来源还没给" || it.NextTry != "按计划时间" || it.Retryable {
					t.Errorf("%s: item %+v", name, it)
				}
			}
		}
	})

	t.Run("asked and failed", func(t *testing.T) {
		t.Parallel()
		runs := []runview.Row{asked("DFF", "failed", "", "retryable", 0)}
		c := categoryOf(t, completionOf(t, cell(1, "DFF"), nil, runs), "macro")
		if len(c.Open) != 1 || c.Open[0].Reason != "来源报错" || c.Open[0].Attempts != 1 {
			t.Fatalf("open %+v", c.Open)
		}
		if dayLevel(c, day) == LevelOK || c.Done == c.Total {
			t.Errorf("12-23 is %q with %d of %d done", dayLevel(c, day), c.Done, c.Total)
		}
	})
}

// covers: A1
func TestMissingLedgerItemIsNeverDoneWhenItsRunIsNotCounted(t *testing.T) {
	t.Parallel()
	jobs := []Job{{ID: "option_open", Kind: KindListedOnly, Zone: "America/New_York", Calendar: "XNYS",
		Datasets: []string{"obs.option_open"}}}
	// AAPL is planned, ran and is ok in the coverage, and has no item; GONE has one and is not of the plan.
	cells := []coverage.Cell{{Day: completionDay, Dataset: "obs.option_open", Keys: 2, OK: 2}}
	work := append(doneOn("obs.option_open", "INTC", "2026-12-22", "2026-12-23", completionDay),
		doneOn("obs.option_open", "GONE", completionDay)...)
	runs := cRuns{}
	for _, key := range []string{"AAPL", "INTC", "batch-1"} {
		runs = append(runs, runview.Row{SessionDay: completionDay, Dataset: "obs.option_open", Key: key,
			Status: "done", Usable: 3})
	}

	c := categoryOf(t, completionWith(t, jobs, cells, work, runs), "options")

	if got := openSubjects(c); !slices.Equal(got, []string{"option_open AAPL"}) {
		t.Fatalf("open %v", got)
	}
	if dayLevel(c, completionDay) == LevelOK || c.Done == c.Total || c.Open[0].Reason == "没有拉过" {
		t.Errorf("12-24 is %q with %d of %d done: %+v", dayLevel(c, completionDay), c.Done, c.Total, c.Open[0])
	}
}
