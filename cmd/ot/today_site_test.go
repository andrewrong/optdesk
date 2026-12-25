package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/compute"
	"github.com/andrewrong/optdesk/internal/compute/optionledger"
	"github.com/andrewrong/optdesk/internal/compute/optionnotice"
	"github.com/andrewrong/optdesk/internal/compute/optionstruct"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/structures_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/mark"
)

// todayWorld is the account behind the today page: cash, and SGOV shares at 100 dollars.
type todayWorld struct {
	cash, sgov string
	aliases    []string
	builds     int
}

type todayAccount struct {
	store.AccountReader
	w *todayWorld
}

func (a todayAccount) Positions(_ context.Context, alias, day string) ([]store.Position, error) {
	if alias != "a" || day != "2026-12-24" {
		return []store.Position{}, nil
	}
	// a capture is a day with positions; without SGOV the account holds one other share
	symbol, quantity := "SGOV", a.w.sgov
	if quantity == "" {
		symbol, quantity = "OTHER", "10"
	}
	return []store.Position{{Alias: alias, SessionDay: day, Symbol: symbol, SecType: "stock", Currency: "USD", ConID: 7,
		Multiplier: "1", Quantity: quantity}}, nil
}

func (a todayAccount) Values(_ context.Context, alias, day string) ([]store.AccountValue, error) {
	if (alias != "a" && alias != "wife") || day != "2026-12-24" {
		return []store.AccountValue{}, nil
	}
	value := func(tag, v string) store.AccountValue {
		return store.AccountValue{Alias: alias, SessionDay: day, Tag: tag, Value: v, Currency: "USD"}
	}
	return []store.AccountValue{value("NetLiquidation", "100000"), value("TotalCashValue", a.w.cash)}, nil
}

func (todayAccount) Executions(context.Context, string, string, string) ([]store.Execution, error) {
	return []store.Execution{}, nil
}

type todayMarks struct{}

func (todayMarks) Marks(_ context.Context, alias, day string) ([]mark.PositionMark, error) {
	return []mark.PositionMark{{Alias: alias, SessionDay: day, ConID: 7, Currency: "USD", Price: "100", Basis: "close", Status: "ok"}}, nil
}

var todayClock = fakeClock{time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)}

// todaySite is a site over w whose sold puts are the TSM spread of closedLedger.
func todaySite(t *testing.T, w *todayWorld, with ...func(*siteReaders)) http.Handler {
	t.Helper()
	a, _ := testApp(t, "OT_UNUSED=1\n")
	a.deps.structuresListPage, a.deps.structureDetailPage = structures_page.NewListPage, structures_page.NewDetailPage
	a.deps.newOptionNotices, a.deps.noticeParams = optionnotice.New, optionnotice.DefaultParams
	a.deps.optionNoticesPage = func(zone *time.Location, runID, buildID, scope, main string, aliases []string,
		account store.AccountReader, cands store.CandidateReader, earn store.EarningsDateReader, sessions store.SessionDayReader,
		rule compute.OptionNotices, params compute.NoticeParams, margin noticeMargin) pages.Page {
		w.builds++
		return newOptionNoticesPage(zone, runID, buildID, scope, main, aliases, account, cands, earn, sessions, rule, params, margin)
	}
	rd := siteReaders{
		ledger: closedLedger{}, optionLedger: closedLedger{}, account: todayAccount{w: w}, noticeAccount: todayAccount{w: w},
		sessions: closedSessions{}, marks: todayMarks{}, ledgers: optionledger.New, structures: optionstruct.New,
		cands: demoCandidates{}, earnings: emptyCompanyEarnings{},
		aliases: w.aliases,
	}
	if rd.aliases == nil {
		rd.aliases = []string{"a"} // the main account of the test book
	}
	for _, set := range with {
		set(&rd)
	}
	return siteHandler(a, todayClock, "2026-12-25", rd, echoHandler, http.NotFoundHandler())
}

func todayGet(t *testing.T, h http.Handler, path, etag string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	if etag != "" {
		r.Header.Set("If-None-Match", etag)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// covers: A1
func TestTodayRouteServes(t *testing.T) {
	t.Parallel()
	rec := todayGet(t, todaySite(t, &todayWorld{cash: "500"}), "/today", "")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"schema":"today_page","schema_version":1`) {
		t.Fatalf("GET /today: %d %s", rec.Code, body)
	}
	at := -1
	for _, block := range []string{"macro", "company", "account", "coming"} {
		next := strings.Index(body, `"`+block+`":{"`)
		if next <= at {
			t.Fatalf("block %s is missing or out of order: %s", block, body)
		}
		at = next
	}
}

// covers: A5
func TestTodayCashMatchesHousehold(t *testing.T) {
	t.Parallel()
	short := func(total string) string { return "现金加 SGOV 还差 " + strings.TrimPrefix(total, "\u2212") }
	cases := map[string]struct {
		sgov    string
		aliases []string
		want    func(total string) string
	}{
		"one account":  {"", nil, short},
		"two accounts": {"", []string{"a", "wife"}, short},
		"with SGOV": {"20", nil, func(total string) string {
			return "现金加 SGOV 还差 $27,500（家庭页“指派后现金”合计 " + total + "，另有 SGOV $2,000）"
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := todaySite(t, &todayWorld{cash: "500", sgov: c.sgov, aliases: c.aliases})
			type cell struct{ Text string }
			var household struct {
				CashAfter struct {
					Rows   []struct{ Amount cell }
					Totals []cell
				} `json:"cash_after"`
			}
			if err := json.Unmarshal(todayGet(t, h, "/household", "").Body.Bytes(), &household); err != nil {
				t.Fatal(err)
			}
			// the family page shows the figure in the total, or in the one row of a book of one account
			var total string
			switch after := household.CashAfter; {
			case len(after.Totals) > 0:
				total = after.Totals[0].Text
			case len(after.Rows) == 1:
				total = after.Rows[0].Amount.Text
			}
			if !strings.HasPrefix(total, "\u2212") {
				t.Fatalf("the world is short of cash, household says %q", total)
			}
			var today struct {
				Account struct{ Sentence string }
			}
			if err := json.Unmarshal(todayGet(t, h, "/today", "").Body.Bytes(), &today); err != nil {
				t.Fatal(err)
			}
			if want := c.want(total); !strings.Contains(today.Account.Sentence, want) {
				t.Fatalf("sentence %q, want it to hold %q", today.Account.Sentence, want)
			}
		})
	}
}

// covers: A7
func TestTodayNotModifiedSkipsBuild(t *testing.T) {
	t.Parallel()
	w := &todayWorld{cash: "500"}
	h := todaySite(t, w)
	first := todayGet(t, h, "/today", "")
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || tag == "" {
		t.Fatalf("first: %d etag %q", first.Code, tag)
	}
	builds := w.builds
	rec := todayGet(t, h, "/today", tag)
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 || w.builds != builds {
		t.Fatalf("unchanged: %d, %d bytes, builds %d then %d", rec.Code, rec.Body.Len(), builds, w.builds)
	}
	w.cash = "90000"
	rec = todayGet(t, h, "/today", tag)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == tag || w.builds == builds {
		t.Fatalf("changed data: %d etag %q builds %d", rec.Code, rec.Header().Get("ETag"), w.builds)
	}
}
