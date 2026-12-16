package main

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionledger"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/structures_page"
	"github.com/andrewrong/optdesk/internal/store"
)

type noFlexRows struct{ store.OptionLedgerReader }

func (noFlexRows) FlexTradeRows(context.Context, string) ([]store.FlexTradeRow, error) {
	return nil, nil
}

type noSessionDays struct{ store.SessionDayReader }

func (noSessionDays) SessionDays(context.Context, string, contracts.Day, contracts.Day) ([]contracts.SessionDay, error) {
	return nil, nil
}

// walletRule holds one short put for the alias "wife" and nothing for the others.
type walletRule struct{}

func (walletRule) Evaluate(in compute.StructureInput, _ compute.StructureParams) compute.StructureResult {
	if in.Alias != "wife" {
		return compute.StructureResult{}
	}
	return compute.StructureResult{Structures: []compute.Structure{{ID: "wife:T1:1", Alias: "wife", Underlying: "WDC", Kind: "short_put",
		Legs: []compute.StructureLeg{{Right: "P", Strike: "100", Expiry: "2026-11-20", Quantity: "-1"}}}}}
}

// cannedNotices is what the notices page says: a block for m and wife (the margin source of wife is estimate), none for c.
const cannedNotices = `{"schema":"option_notices_page","accounts":[
{"alias":"m","notices":[],"cushion_text":null},
{"alias":"wife","cushion_text":"安全垫 66.0%；保证金占用 40.0% → 行权后 55.0%（提醒 70.0%，行动 80.0%）；估算（按 Flex 持仓，数据日 2026-11-05）",
 "notices":[{"severity":"act"},{"severity":"warn"},{"severity":"warn"},{"severity":"info"}]}]}`

// structuresListOf builds the list page of the book m (main), wife and c (both statement only) with the real list
// page over fakes and the notices page replaced by cannedNotices.
func structuresListOf(t *testing.T) map[string]any {
	t.Helper()
	a, _ := testApp(t, "")
	a.profile.Name = "real"
	writeBookText(t, a, bookText("m", "m", "wife", "c")+"statement = [\"wife\", \"c\"]\n")
	prev := a.getenv
	a.getenv = func(k string) string {
		if k == marginSourcesEnv {
			return "wife=estimate"
		}
		return prev(k)
	}
	a.deps.structuresListPage = structures_page.NewListPage
	a.deps.newOptionNotices = func() compute.OptionNotices { return demoNoticeRule{} }
	a.deps.noticeParams = func() compute.NoticeParams { return compute.NoticeParams{} }
	a.deps.optionNoticesPage = func(*time.Location, string, string, string, string, []string, store.AccountReader,
		store.CandidateReader, store.EarningsDateReader, store.SessionDayReader, compute.OptionNotices, compute.NoticeParams,
		noticeMargin) pages.Page {
		return pages.Page{Build: func(context.Context, store.SeriesReader, contracts.Day, time.Time) ([]byte, error) {
			return []byte(cannedNotices), nil
		}}
	}
	rd := siteReaders{ledger: noFlexRows{}, sessions: noSessionDays{}, ledgers: optionledger.New,
		structures: func() compute.OptionStructures { return walletRule{} }, aliases: []string{"m", "wife", "c"},
		cands: demoCandidates{}, noticeAccount: demoNoticeAccount{}}
	vm, err := buildPositions(t.Context(), a, positionsClock, "2026-11-05", rd, kindList, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]any{}
	if err := json.Unmarshal(vm, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStructuresListIncludesStatementAlias(t *testing.T) {
	t.Parallel()
	// covers: A1
	m := structuresListOf(t)
	accts, _ := m["accounts"].([]any)
	if len(accts) != 1 {
		t.Fatalf("accounts = %v", m["accounts"])
	}
	w := accts[0].(map[string]any)
	if w["alias"] != "wife" || w["margin_text"] != "保证金占用 40.0% → 行权后 55.0%（提醒 70.0%，行动 80.0%）；估算（按 Flex 持仓，数据日 2026-11-05）" ||
		w["act_count"] != 1.0 || w["warn_count"] != 2.0 {
		t.Fatalf("w = %v", w)
	}
	rows := m["groups"].([]any)[1].(map[string]any)["rows"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["account"] != "wife" {
		t.Fatalf("rows = %v", rows)
	}
}

func TestStructuresListSkipsEmptyAlias(t *testing.T) {
	t.Parallel()
	m := structuresListOf(t)
	for _, a := range m["accounts"].([]any) {
		if al := a.(map[string]any)["alias"]; al == "c" || al == "m" {
			t.Fatalf("account %v has no option positions but has a summary", al)
		}
	}
	for _, g := range m["groups"].([]any) {
		for _, r := range g.(map[string]any)["rows"].([]any) {
			if acct := r.(map[string]any)["account"]; acct != "wife" {
				t.Fatalf("row of account %v, want wife only", acct)
			}
		}
	}
}
