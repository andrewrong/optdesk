package home_page_test

import (
	"strings"
	"testing"
)

const marginNoticesDoc = `{"schema":"option_notices_page","schema_version":1,"accounts":[
 {"alias":"wife","notices":[
  {"severity":"act","title":"保证金占用偏高 Margin usage is high","contract":"—","expiry":null,"facts":[
   {"label":"来源 Source","text":"估算（按 Flex 持仓，前一交易日）"},
   {"label":"当前占用 Current usage","text":"38.6%"},
   {"label":"行权后占用 After exercise","text":"72.0%"},
   {"label":"提醒阈值 Warn limit","text":"50.0%"},
   {"label":"处理阈值 Act limit","text":"70.0%"}]}
 ]}]}`

func TestTodayItemMarginUsage(t *testing.T) {
	t.Parallel()
	// covers: A6
	in := input(t)
	in.Notices = []byte(marginNoticesDoc)
	out := composeToday(t, in)
	if out.Today == nil || len(out.Today.Items) != 1 {
		t.Fatalf("today %+v", out.Today)
	}
	it := out.Today.Items[0]
	want := "wife：保证金占用 38.6% → 行权后 72.0%（阈值 50%/70%），估算（按 Flex 持仓，前一交易日）"
	if it.Severity != "act" || it.Title != "保证金占用偏高" || it.Text != want || it.Href != "/options/notices" {
		t.Fatalf("item %+v", it)
	}
}

func TestTodayItemEstimateAccountShowsDataDay(t *testing.T) {
	t.Parallel()
	in := input(t)
	in.Notices = []byte(strings.Replace(marginNoticesDoc, "前一交易日", "数据日 2026-12-15", 1))
	out := composeToday(t, in)
	if out.Today == nil || len(out.Today.Items) != 1 {
		t.Fatalf("today %+v", out.Today)
	}
	want := "wife：保证金占用 38.6% → 行权后 72.0%（阈值 50%/70%），估算（按 Flex 持仓，数据日 2026-12-15）"
	if got := out.Today.Items[0].Text; got != want {
		t.Fatalf("text %q", got)
	}
}
