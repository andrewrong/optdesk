package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// rcRows is a request reader that answers the rows it holds, newest first.
type rcRows struct{ rows []jobrequest.Row }

func (r rcRows) Recent(context.Context, int) ([]jobrequest.Row, error) { return r.rows, nil }
func (rcRows) Get(context.Context, int64) (jobrequest.Row, bool, error) {
	return jobrequest.Row{}, false, nil
}
func (rcRows) Close() error { return nil }

const rcWatch = `
[[underlying]]
issuer = "cik:0000320193"
market = "US"
symbol = "AAPL"
sec_type = "STK"
exchange = "SMART"
currency = "USD"
con_id = 1001

[[underlying]]
issuer = "cik:0000789019"
market = "US"
symbol = "MSFT"
sec_type = "STK"
exchange = "SMART"
currency = "USD"
con_id = 1002
`

type rcState struct {
	Market    string `json:"market"`
	Symbol    string `json:"symbol"`
	State     string `json:"state"`
	KeysDone  int    `json:"keys_done"`
	KeysTotal int    `json:"keys_total"`
	Reason    string `json:"reason_text"`
}

// recapturesOf serves the candidates page over the rows and returns the recaptures of its data.
func recapturesOf(t *testing.T, rows []jobrequest.Row) []rcState {
	t.Helper()
	a, _ := testApp(t, "")
	a.deps.newRuleParams = newDeps().newRuleParams
	a.deps.optionCandidatesPage = newDeps().optionCandidatesPage
	if err := writeFile(a.getenv("OT_HOME")+"/watch.toml", rcWatch); err != nil {
		t.Fatal(err)
	}
	h := siteHandler(a, candidatesClock, "", siteReaders{jobReq: rcRows{rows}}, echoHandler, http.NotFoundHandler())
	rec := candidatesGet(t, h, http.MethodGet, "/"+siteCandidatesRoute)
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var page struct {
		Recaptures []rcState `json:"recaptures"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page.Recaptures
}

func rcRow(id int64, job, scope string, state jobrequest.State, reason string) jobrequest.Row {
	return jobrequest.Row{ID: id, State: state, Reason: reason,
		Request: jobrequest.Request{JobID: job, Day: "2026-11-06", Scope: scope}}
}

func rcFind(t *testing.T, got []rcState, market, symbol string) rcState {
	t.Helper()
	for _, s := range got {
		if s.Market == market && s.Symbol == symbol {
			return s
		}
	}
	t.Fatalf("no state of %s %q in %+v", market, symbol, got)
	return rcState{}
}

// covers: A3
func TestRecaptureProgressOnCandidatesPage(t *testing.T) {
	t.Parallel()
	got := recapturesOf(t, []jobrequest.Row{
		rcRow(9, "option_recapture", "AAPL", jobrequest.StateRunning, ""),
		rcRow(8, "option_recapture", "", jobrequest.StateQueued, ""),
		rcRow(7, "option_recapture", "AAPL", jobrequest.StateDone, "completed"),
	})
	if s := rcFind(t, got, "us", "AAPL"); s.State != "running" || s.KeysDone != 0 || s.KeysTotal != 1 {
		t.Errorf("underlying %+v, want running 0 of 1 (the newest request of the scope)", s)
	}
	if s := rcFind(t, got, "us", ""); s.State != "queued" || s.KeysDone != 0 || s.KeysTotal != 2 {
		t.Errorf("market %+v, want queued 0 of 2 (the two names of the watch list)", s)
	}
}

// covers: A4
func TestRecaptureReasonOnCandidatesPage(t *testing.T) {
	t.Parallel()
	got := recapturesOf(t, []jobrequest.Row{
		rcRow(9, "option_recapture", "AAPL", jobrequest.StateRefused, "market_closed"),
		rcRow(8, "option_recapture", "MSFT", jobrequest.StateFailed, "error"),
		rcRow(7, "option_recapture_jp", "", jobrequest.StateRefused, "job_running"),
	})
	want := map[string]string{
		"AAPL": "该市场当前闭市，没有重新抓取",
		"MSFT": "重新抓取出错，请稍后再试",
	}
	for sym, text := range want {
		if s := rcFind(t, got, "us", sym); s.Reason != text {
			t.Errorf("%s reason %q, want %q", sym, s.Reason, text)
		}
	}
	if s := rcFind(t, got, "jp", ""); s.State != "refused" || s.Reason != "期权抓取或候选计算正在运行，请稍后再试" {
		t.Errorf("jp %+v", s)
	}
}
