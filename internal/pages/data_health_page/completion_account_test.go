package data_health_page

import (
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

func TestCompletionListsAccountItemsUnderTheirJobs(t *testing.T) {
	t.Parallel()
	// covers: A6
	jobs := append(completionJobs(),
		Job{ID: "statement_capture", Kind: KindAnyDay, Zone: "America/New_York", Calendar: "XNYS", Datasets: []string{"account.capture"}},
		Job{ID: "position_marks_jp", Kind: KindTodayOnly, Zone: "Asia/Tokyo", Calendar: "XNYS", Datasets: []string{"account.position_mark"}},
		Job{ID: "option_ledger", Kind: KindListedOnly, Zone: "America/New_York", Calendar: "XNYS", Datasets: []string{"optionledger.flex_trade_row"}})
	given := func(dataset, subject string) workitemapi.Item {
		return ledgerItem(dataset, subject, workitemapi.StateGivenUp, 3, time.Time{})
	}
	work := cWork{
		given("account.capture", "daily"), given("account.capture", "wife"), given("account.position_mark", "daily"),
		given("account.position_mark.jp", "daily"), given("optionledger.flex_trade_row", "mine"),
	}

	vm := completionWith(t, jobs, nil, work, nil)

	var got []string
	for _, it := range categoryOf(t, vm, "account").Open {
		got = append(got, it.Job+" "+it.Subject)
	}
	slices.Sort(got)
	want := []string{"account_capture daily", "option_ledger mine", "position_marks daily", "position_marks_jp daily",
		"statement_capture wife"}
	if !slices.Equal(got, want) {
		t.Fatalf("open items %v, want %v", got, want)
	}
}
