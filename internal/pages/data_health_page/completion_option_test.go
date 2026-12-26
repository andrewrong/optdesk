package data_health_page

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

// covers: A6
func TestOptionCompletionListsStocksNotBatches(t *testing.T) {
	t.Parallel()
	jobs := append(completionJobs(),
		Job{ID: "option_open_jp", Kind: KindListedOnly, Zone: "Asia/Tokyo", Calendar: "XNYS", Datasets: []string{"obs.option_open.jp"}},
		Job{ID: "spot_refresh_us", Kind: KindTodayOnly, Zone: "America/New_York", Calendar: "XNYS", Datasets: []string{"obs.spot_price"}})
	given := func(dataset, subject string) workitemapi.Item {
		return ledgerItem(dataset, subject, workitemapi.StateGivenUp, 1, time.Time{})
	}
	work := cWork{given("obs.option_open", "AAPL"), given("obs.option_open", "NVDA"), given("obs.option_open.jp", "7203"),
		given("obs.option_eod", "SPY")}
	for _, k := range [][2]string{{"obs.option_open", "AAPL"}, {"obs.option_open.jp", "7203"}, {"obs.option_eod", "SPY"}} {
		work = append(work, doneOn(k[0], k[1], "2026-12-22", "2026-12-23")...)
	}
	// The batches and the slots of the old runs are still in the coverage.
	cells := []coverage.Cell{
		{Day: completionDay, Dataset: "obs.option_open", Keys: 2, Missing: 1, MissingKeys: []string{"batch-002"}},
		{Day: completionDay, Dataset: "obs.spot_price", Keys: 2, Missing: 1, MissingKeys: []string{"1000"}},
	}

	vm := completionWith(t, jobs, cells, work, nil)

	var got []string
	for _, c := range vm.Categories {
		for _, it := range c.Open {
			got = append(got, c.Key+" "+it.Job+" "+it.Name)
			if strings.Contains(it.Name+it.Subject, "batch") {
				t.Errorf("a batch is listed: %+v", it)
			}
		}
	}
	slices.Sort(got)
	want := []string{"options option_eod 期权收盘报价 SPY", "options option_open 期权开盘报价 AAPL",
		"options option_open 期权开盘报价 NVDA", "options option_open_jp 期权开盘报价 7203"}
	if !slices.Equal(got, want) {
		t.Fatalf("open items %q, want %q", got, want)
	}
}
