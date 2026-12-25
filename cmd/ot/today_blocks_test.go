package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/macroevent"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

type brokenUnderlyings struct{ underlying.Reader }

func (brokenUnderlyings) Current(context.Context) ([]underlying.Row, error) {
	return nil, errors.New("boom")
}

type payrollEvents struct{ macroevent.Reader }

func (payrollEvents) Between(context.Context, contracts.Day, contracts.Day) ([]macroevent.Event, error) {
	return []macroevent.Event{{Date: "2027-01-08", Kind: "employment_situation"}}, nil
}

// covers: A6
func TestTodayComingSurvivesCompanyFailure(t *testing.T) {
	t.Parallel()
	h := todaySite(t, &todayWorld{cash: "500"}, func(rd *siteReaders) {
		rd.underlying, rd.macroEvents = brokenUnderlyings{}, payrollEvents{}
	})
	rec := todayGet(t, h, "/today", "")
	var page struct {
		Coming struct {
			Reason string
			Rows   []struct{ Text string }
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("GET /today: %d %v", rec.Code, err)
	}
	got := page.Coming
	if len(got.Rows) != 1 || !strings.Contains(got.Rows[0].Text, "非农") || !strings.Contains(got.Reason, "财报") {
		t.Fatalf("coming %+v", got)
	}
}

// expiringLedger holds one sold TSM put that expires in four days; expiringAccount captured the same.
type expiringLedger struct{ closedLedger }

func (expiringLedger) StoredAliases(context.Context) ([]string, error) { return []string{"a"}, nil }

func (expiringLedger) FlexTradeRows(context.Context, string) ([]store.FlexTradeRow, error) {
	attrs := strings.ReplaceAll(demoOptAttrs("20261229", "300", "P", "-1", "400", "O", "", "20261201"), "DEMO", "TSM")
	attrs = strings.Replace(attrs, `{`, `{"tradePrice":"4",`, 1)
	return []store.FlexTradeRow{{Alias: "a", LevelOfDetail: "EXECUTION", TransactionID: "t1", Revision: 1, Attributes: attrs}}, nil
}

type expiringAccount struct{ todayAccount }

func (expiringAccount) Positions(_ context.Context, alias, day string) ([]store.Position, error) {
	if alias != "a" || day != "2026-12-24" {
		return []store.Position{}, nil
	}
	return []store.Position{{Alias: alias, SessionDay: day, Symbol: "TSM", SecType: "option", Currency: "USD", ConID: 7,
		Expiry: "2026-12-29", Strike: "300", Right: "P", Multiplier: "100", Quantity: "-1"}}, nil
}

type todayAccountJSON struct {
	Account struct {
		Sentence string
		Items    []struct{ Title, Detail, Tone string }
	}
}

func expiringToday(t *testing.T) todayAccountJSON {
	t.Helper()
	w := &todayWorld{cash: "90000"}
	h := todaySite(t, w, func(rd *siteReaders) {
		account := expiringAccount{todayAccount{w: w}}
		rd.ledger, rd.optionLedger = expiringLedger{}, expiringLedger{}
		rd.account, rd.noticeAccount, rd.aliases = account, account, []string{"a"}
	})
	rec := todayGet(t, h, "/today", "")
	var page todayAccountJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("GET /today: %d %v", rec.Code, err)
	}
	return page
}

// covers: A8
func TestTodayExpiringSoldPutCountsOnce(t *testing.T) {
	t.Parallel()
	got := expiringToday(t).Account
	if len(got.Items) != 1 || !strings.HasPrefix(got.Sentence, "1 件事要处理") {
		t.Fatalf("account %+v", got)
	}
}

// covers: A8
func TestTodayDecisionNamesContractAndReason(t *testing.T) {
	t.Parallel()
	items := expiringToday(t).Account.Items
	if len(items) != 1 {
		t.Fatalf("items %+v", items)
	}
	if got := items[0]; got.Title != "TSM 300 put，12 月 29 日到期" || !strings.Contains(got.Detail, "临近到期") {
		t.Fatalf("item %+v", got)
	}
}
