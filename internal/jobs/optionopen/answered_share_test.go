package optionopen

import (
	"context"
	"encoding/csv"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// sampleRows reads a tab separated capture of the stored rows (testdata) as one map per row.
func sampleRows(t *testing.T, file string) []map[string]string {
	t.Helper()
	f, err := os.Open("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.Comma = '\t'
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]string
	for _, rec := range recs[1:] {
		m := map[string]string{}
		for i, name := range recs[0] {
			m[name] = rec[i]
		}
		out = append(out, m)
	}
	return out
}

// sampleQuote is the broker answer that was stored as the first captured row of the status and code with the given
// bid and ask presence.
func sampleQuote(t *testing.T, status, code string, hasAsk bool) broker.Quote {
	t.Helper()
	for _, r := range sampleRows(t, "option_open_rows.txt") {
		if r["status"] != status || r["error_code"] != code || r["bid"] != "NULL" || (r["ask"] != "NULL") != hasAsk {
			continue
		}
		mdt, err := strconv.Atoi(r["market_data_type"])
		if err != nil {
			t.Fatal(err)
		}
		q := broker.Quote{Status: broker.StatusNoData, MarketDataType: mdt}
		if iv, err := strconv.ParseFloat(r["iv_decimal"], 64); err == nil {
			q.Status, q.ImpliedVol = broker.StatusPartial, &iv
		}
		if ask, err := strconv.ParseFloat(r["ask"], 64); err == nil {
			q.Status, q.Ask = broker.StatusPartial, &ask
		}
		if code == codeNoQuote {
			q.Missing = []broker.MissingField{{Field: "bid", Reason: broker.MissingInvalid}, {Field: "ask", Reason: broker.MissingInvalid}}
		}
		return q
	}
	t.Fatalf("no captured row of status %s code %s", status, code)
	return broker.Quote{}
}

// putStore is seed with puts inside the band: nothing of them is held.
func putStore(stocks, perStock int) *pullStores {
	s := seed(stocks, perStock)
	for i := range s.items {
		s.items[i].Class = "puts"
	}
	for u := range s.refs {
		for k := range s.refs[u] {
			s.refs[u][k].Strike = strconv.FormatFloat(95-float64(k)*0.05, 'f', 2, 64)
		}
	}
	return s
}

// scripted is a broker that answers ok unless script gives another quote for the n-th ask (from 1) of an instrument.
type scripted struct {
	*fakeBroker
	asks map[int]int
}

func script(b *fakeBroker, answer func(id, n int) *broker.Quote) scripted {
	sc := scripted{b, map[int]int{}}
	b.opt = func(_ int, cs []broker.Contract) ([]broker.Quote, error) {
		qs := okQuotes(b.clk, cs)
		for i, c := range cs {
			id := int(c.ConID / 10)
			sc.asks[id]++
			if q := answer(id, sc.asks[id]); q != nil {
				qs[i] = *q
				qs[i].Contract, qs[i].ReceivedAt = c, b.clk.Now()
			}
		}
		return qs, nil
	}
	return sc
}

// wantAsks checks how often each instrument of the plan was asked.
func wantAsks(t *testing.T, s *pullStores, sc scripted, want func(id int) int) {
	t.Helper()
	for _, it := range s.items {
		if got := sc.asks[it.InstrumentID]; got != want(it.InstrumentID) {
			t.Errorf("instrument %d asked %d times, want %d", it.InstrumentID, got, want(it.InstrumentID))
		}
	}
}

func silent(t *testing.T) *broker.Quote {
	t.Helper()
	q := sampleQuote(t, "3", "NULL", false)
	return &q
}

func TestPullStockAtShareIsDone(t *testing.T) { // covers: A1
	t.Parallel()
	s := putStore(1, 20)
	q := silent(t)
	sc := script(newFake(100), func(id, _ int) *broker.Quote {
		if id == 1000 { // 19 of 20 answered: 95 percent
			return q
		}
		return nil
	})
	j := newPull(t, s, sc.fakeBroker)
	if res := runAll(t, j); res.Err != nil {
		t.Fatalf("first run: %v", res.Err)
	}
	if res := runAll(t, j); res.Err != nil {
		t.Fatalf("second run: %v", res.Err)
	}
	wantAsks(t, s, sc, func(int) int { return 1 })
}

func TestPullStockUnderShareAsksUnansweredOnce(t *testing.T) { // covers: A2
	t.Parallel()
	s := putStore(1, 20)
	q := silent(t)
	sc := script(newFake(100), func(id, n int) *broker.Quote {
		if id < 1010 && n == 1 {
			return q
		}
		return nil
	})
	res := runAll(t, newPull(t, s, sc.fakeBroker))
	if res.Err != nil || res.Usable != 20 || res.Returned != 20 {
		t.Fatalf("err %v usable %d returned %d, want all 20 ok after the extra round", res.Err, res.Usable, res.Returned)
	}
	wantAsks(t, s, sc, func(id int) int {
		if id < 1010 {
			return 2
		}
		return 1
	})
}

func TestPullNoQuoteAndAskOnlyAreAnswered(t *testing.T) { // covers: A3
	t.Parallel()
	s := putStore(1, 20)
	noQ, askOnly := sampleQuote(t, "3", codeNoQuote, false), sampleQuote(t, "2", "NULL", true)
	sc := script(newFake(100), func(id, _ int) *broker.Quote {
		switch {
		case id < 1006:
			return &noQ
		case id < 1012:
			return &askOnly
		}
		return nil
	})
	j := newPull(t, s, sc.fakeBroker)
	for range 2 {
		if res := runAll(t, j); res.Err != nil {
			t.Fatal(res.Err)
		}
	}
	wantAsks(t, s, sc, func(int) int { return 1 })
}

func TestPullOtherStocksOfBatchNotAsked(t *testing.T) { // covers: A6
	t.Parallel()
	s := putStore(2, 20)
	q := silent(t)
	sc := script(newFake(100), func(id, _ int) *broker.Quote {
		if id == 1000 || (id >= 2000 && id < 2010) { // S1 has 95 percent, S2 has 50
			return q
		}
		return nil
	})
	runAll(t, newPull(t, s, sc.fakeBroker))
	wantAsks(t, s, sc, func(id int) int {
		if id >= 2000 && id < 2010 {
			return 2
		}
		return 1
	})
}

// gevCounts is the expected and the unanswered contracts of GEV on 2026-12-22 (the captured counts by stock).
func gevCounts(t *testing.T) (expected, unanswered int) {
	t.Helper()
	for _, r := range sampleRows(t, "option_open_stocks.txt") {
		if r["session_day"] == "2026-12-22" && r["underlying_id"] == "733" {
			expected, _ = strconv.Atoi(r["should"])
			unanswered, _ = strconv.Atoi(r["no_answer"])
		}
	}
	if expected != 99 || unanswered != 64 {
		t.Fatalf("captured counts %d/%d", unanswered, expected)
	}
	return expected, unanswered
}

func TestPullEndsAfterOneExtraRound(t *testing.T) { // covers: A7
	t.Parallel()
	expected, unanswered := gevCounts(t)
	s := putStore(1, expected)
	q := silent(t)
	sc := script(newFake(100), func(id, _ int) *broker.Quote {
		if id < 1000+unanswered {
			return q
		}
		return nil
	})
	j := newPull(t, s, sc.fakeBroker)
	for range 3 { // the runner asking the key again asks the broker nothing more
		res := runAll(t, j)
		if res.Err == nil || res.Err.Kind() != contracts.Permanent || !strings.Contains(res.Err.Error(), "S1 35/99 (35.4%)") {
			t.Fatalf("err %v, want a Permanent end naming S1 35/99 (35.4%%)", res.Err)
		}
	}
	wantAsks(t, s, sc, func(id int) int {
		if id < 1000+unanswered {
			return 2
		}
		return 1
	})
}

func TestPullShareRuleSameForJP(t *testing.T) { // covers: A8
	t.Parallel()
	for _, tc := range []struct {
		name   string
		silent int
		asks   int
		end    string
	}{{"at the share", 1, 1, ""}, {"under the share", 10, 2, "S1 10/20 (50.0%)"}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := putStore(1, 20)
			for i := range s.refs[1] {
				s.refs[1][i].Expiry = "2027-01-10"
			}
			clk := clockwork.NewFakeClockAt(time.Date(2026, 11, 11, 0, 5, 0, 0, time.UTC))
			q := silent(t)
			sc := script(&fakeBroker{clk: clk, spots: []float64{100}}, func(id, _ int) *broker.Quote {
				if id < 1000+tc.silent {
					return q
				}
				return nil
			})
			j, err := NewPullJP(PullDeps{Broker: sc.fakeBroker, Plans: jpPlans{s}, Contracts: s, Writer: s, Instruments: s, Clock: clk})
			if err != nil {
				t.Fatal(err)
			}
			keys, _, err := j.Plan(context.Background(), pullDay)
			if err != nil {
				t.Fatal(err)
			}
			res := j.Run(context.Background(), pullDay, keys)
			switch {
			case tc.end == "" && res.Err != nil:
				t.Errorf("err %v, want none", res.Err)
			case tc.end != "" && (res.Err == nil || res.Err.Kind() != contracts.Permanent || !strings.Contains(res.Err.Error(), tc.end)):
				t.Errorf("err %v, want a Permanent end with %q", res.Err, tc.end)
			}
			wantAsks(t, s, sc, func(id int) int {
				if id < 1000+tc.silent {
					return tc.asks
				}
				return 1
			})
		})
	}
}

func TestPullHeldContractAskedOnceMore(t *testing.T) { // covers: A5
	t.Parallel()
	s := putStore(1, 40)
	s.items[0].Class = "held"
	q := silent(t)
	sc := script(newFake(100), func(id, _ int) *broker.Quote {
		if id == 1000 || id == 1001 { // the held one and a put: 38 of 40 is 95 percent
			return q
		}
		return nil
	})
	j := newPull(t, s, sc.fakeBroker)
	for range 2 {
		if res := runAll(t, j); res.Err != nil {
			t.Fatal(res.Err)
		}
	}
	wantAsks(t, s, sc, func(id int) int {
		if id == 1000 {
			return 2
		}
		return 1
	})
}

// A run cut after the first round (the job's counts are gone with the process): the done stock still owes its held
// contract the extra ask, and nothing else of it is asked.
func TestPullResumeOfADoneStockAsksOnlyTheHeldContract(t *testing.T) {
	t.Parallel()
	s := putStore(1, 20)
	s.items[0].Class = "held"
	var stored []contracts.OptionOpen
	for _, it := range s.items {
		status := stOK
		if it.InstrumentID == 1000 {
			status = stNoData
		}
		stored = append(stored, storedRow(sessDay, "0945", it.InstrumentID, status))
	}
	if err := s.InsertOptionOpen(context.Background(), stored); err != nil {
		t.Fatal(err)
	}
	sc := script(newFake(100), func(int, int) *broker.Quote { return nil })
	res := runAll(t, newPull(t, s, sc.fakeBroker))
	if res.Err != nil || res.Usable != 20 {
		t.Fatalf("err %v usable %d, want 20 ok", res.Err, res.Usable)
	}
	wantAsks(t, s, sc, func(id int) int {
		if id == 1000 {
			return 1
		}
		return 0
	})
}

func TestPullSilentContractWithoutHistoryOfQuotes(t *testing.T) { // covers: A4
	t.Parallel()
	s := putStore(1, 20)
	// The stored rows of the trading days before 2026-11-11, newest first; the 6th is out of the window.
	days := []int{-1, -2, -5, -6, -7, -8}
	past := func(id, day int, bid *float64) {
		r := storedRow(sessDay.AddDate(0, 0, day), "0945", id, stNoData)
		if bid != nil {
			r.Status, r.Bid = stPartial, bid
		}
		if err := s.InsertOptionOpen(context.Background(), []contracts.OptionOpen{r}); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range days {
		past(1000, d, nil) // never quoted
		past(1100, d, nil) // the other rows that make each day a trading day
	}
	past(1001, -5, new(1.0)) // quoted three trading days ago
	past(1003, -8, new(1.0)) // quoted six trading days ago only
	for _, d := range days[:5] {
		past(1003, d, nil)
	}
	// 1002 has no history at all.
	q := silent(t)
	sc := script(newFake(100), func(id, _ int) *broker.Quote {
		if id < 1004 {
			return q
		}
		return nil
	})
	res := runAll(t, newPull(t, s, sc.fakeBroker))
	if res.Err == nil || !strings.Contains(res.Err.Error(), "S1 18/20") {
		t.Fatalf("err %v, want 18 of 20 answered: the two never quoted are nobody's quote", res.Err)
	}
	wantAsks(t, s, sc, func(id int) int {
		if id == 1001 || id == 1002 {
			return 2
		}
		return 1
	})
	for id, want := range map[int]string{1000: codeNoQuote, 1001: "", 1002: "", 1003: codeNoQuote} {
		r := s.stored[string(pullDay)+"|0945|"+strconv.Itoa(id)]
		if code(r) != want {
			t.Errorf("instrument %d stored with code %q, want %q", id, code(r), want)
		}
	}
}
