package main

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/atombender/go-jsonschema/pkg/types"

	"github.com/andrewrong/optdesk/internal/compute/optionledger"
	"github.com/andrewrong/optdesk/internal/compute/optionnotice"
	"github.com/andrewrong/optdesk/internal/compute/optionstruct"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/structures_page"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
)

// closedLedger holds a TSM 300/290 put spread and a statement that reaches 2026-12-23.
type closedLedger struct{ store.OptionLedgerReader }

func (closedLedger) StoredAliases(context.Context) ([]string, error) { return []string{"main"}, nil }

func (closedLedger) FlexTradeRows(context.Context, string) ([]store.FlexTradeRow, error) {
	row := func(tx, strike, qty, price, proceeds string) store.FlexTradeRow {
		attrs := strings.ReplaceAll(demoOptAttrs("20270108", strike, "P", qty, proceeds, "O", "", "20261201"), "DEMO", "TSM")
		attrs = strings.Replace(attrs, `{`, `{"tradePrice":"`+price+`",`, 1)
		return store.FlexTradeRow{Alias: "main", LevelOfDetail: "EXECUTION", TransactionID: tx, Revision: 1, Attributes: attrs}
	}
	return []store.FlexTradeRow{row("t1", "300", "-1", "4", "400"), row("t2", "290", "1", "2", "-200")}, nil
}

func (closedLedger) LatestOkFetch(context.Context, string, string) (store.FlexFetchRecord, bool, error) {
	return store.FlexFetchRecord{LastDay: "2026-12-23", Status: "ok"}, true, nil
}

// closedAccount has one capture, on 2026-12-24, that holds a stock and no option.
type closedAccount struct{ store.AccountReader }

func (closedAccount) Positions(_ context.Context, alias, day string) ([]store.Position, error) {
	if day != "2026-12-24" {
		return []store.Position{}, nil
	}
	return []store.Position{{Alias: alias, SessionDay: day, Symbol: "OTHER", SecType: "stock", Quantity: "10"}}, nil
}

func (closedAccount) Values(context.Context, string, string) ([]store.AccountValue, error) {
	return []store.AccountValue{}, nil
}

type closedSessions struct{ store.SessionDayReader }

func (closedSessions) SessionDays(_ context.Context, _ string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	var out []contracts.SessionDay
	for _, d := range []string{"2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24"} {
		if contracts.Day(d) >= from && contracts.Day(d) <= to {
			at, err := time.Parse(time.DateOnly, d)
			if err != nil {
				return nil, err
			}
			out = append(out, contracts.SessionDay{SessionDay: types.SerializableDate{Time: at}, IsSession: true})
		}
	}
	return out, nil
}

// covers: A4
func TestClosedLegLeavesDecisions(t *testing.T) {
	t.Parallel()
	a, _ := testApp(t, "OT_UNUSED=1\n")
	a.deps.structuresListPage = structures_page.NewListPage
	a.deps.optionNoticesPage, a.deps.newOptionNotices, a.deps.noticeParams = newOptionNoticesPage, optionnotice.New, optionnotice.DefaultParams
	a.deps.loadFlexFile = func(string) (sources.FlexFile, error) {
		return sources.FlexFile{Logins: []sources.FlexLogin{{Name: "main", TradeQueries: []string{"1"}, Required: true}}}, nil
	}
	rd := siteReaders{
		ledger: closedLedger{}, optionLedger: closedLedger{}, account: closedAccount{}, noticeAccount: closedAccount{},
		sessions: closedSessions{}, ledgers: optionledger.New, structures: optionstruct.New, aliases: []string{"main"},
	}
	clk := fakeClock{time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)}
	without := rd
	without.account = nil
	kept, err := buildPositions(t.Context(), a, clk, "2026-12-25", without, kindList, "", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(kept), `"本周待决策","rows":[{"symbol":"TSM"`) {
		t.Fatalf("without a capture the spread is to be decided: %s", kept)
	}
	list, err := buildPositions(t.Context(), a, clk, "2026-12-25", rd, kindList, "", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(list), `"symbol":"TSM"`) || !strings.Contains(string(list), "疑似已平仓 2 条") {
		t.Errorf("structures list = %s", list)
	}
	home, err := buildHome(t.Context(), a, clk, "2026-12-25", rd)
	if err != nil {
		t.Fatal(err)
	}
	// the options card names the legs in its note; nothing else of the page does
	if !strings.Contains(string(home), `"本周待决策","rows":[]`) || strings.Contains(string(home), `"symbol":"TSM"`) {
		t.Errorf("home = %s", home)
	}
}
