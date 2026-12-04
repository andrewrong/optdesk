package fxrefresh

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *stepClock) Now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *stepClock) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

// snapBroker answers Snapshot with the bid and ask set per call and records the contracts asked.
type snapBroker struct {
	broker.Broker
	bid, ask *float64
	asked    [][]broker.Contract
	err      error
}

// ResolveContract answers a listed contract with a con id of its own per symbol, as the gateway does.
func (s *snapBroker) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	c.ConID = 1000 + int64(len(c.Symbol)) + int64(len(c.Currency))
	return broker.Resolved{Contract: c, Listed: true}, nil
}

func (s *snapBroker) Snapshot(_ context.Context, kind broker.Kind, cs []broker.Contract) ([]broker.Quote, error) {
	if kind != broker.KindSnapshot {
		return nil, errors.New("kind")
	}
	s.asked = append(s.asked, cs)
	if s.err != nil {
		return nil, s.err
	}
	out := make([]broker.Quote, len(cs))
	for i, c := range cs {
		out[i] = broker.Quote{Contract: c, Bid: s.bid, Ask: s.ask}
	}
	return out, nil
}

// slotStore keeps one row per (pair, day) with the store's rule: an intraday write replaces only a row an intraday
// run wrote; an end-of-day write replaces a differing row or an intraday one.
type slotStore struct {
	rows map[string]contracts.FxRate
	by   map[string]string
}

func newSlotStore() *slotStore {
	return &slotStore{rows: map[string]contracts.FxRate{}, by: map[string]string{}}
}

func (s *slotStore) key(r contracts.FxRate) string { return r.Pair + r.RateDay.Format(dayLayout) }

func (s *slotStore) UpsertFxRatesIntraday(_ context.Context, rows []contracts.FxRate, by string) (bar.FxWriteCount, error) {
	var c bar.FxWriteCount
	for _, r := range rows {
		k := s.key(r)
		if _, ok := s.rows[k]; ok && !strings.HasPrefix(s.by[k], IntradayWrittenByPrefix) {
			c.Unchanged++
			continue
		}
		s.rows[k], s.by[k] = r, by
		c.Written++
	}
	return c, nil
}

func (s *slotStore) UpsertFxRates(_ context.Context, rows []contracts.FxRate, by string) (bar.FxWriteCount, error) {
	var c bar.FxWriteCount
	for _, r := range rows {
		k := s.key(r)
		old, ok := s.rows[k]
		if ok && old.Rate == r.Rate && !strings.HasPrefix(s.by[k], IntradayWrittenByPrefix) {
			c.Unchanged++
			continue
		}
		s.rows[k], s.by[k] = r, by
		c.Written++
	}
	return c, nil
}

func newIntraday(t *testing.T, b broker.Broker, w bar.FxRateIntradayUpserter, clk *stepClock) contracts.Job {
	t.Helper()
	j, err := buildIntraday(intradayBytes, b, w, clk)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func runIntraday(t *testing.T, j contracts.Job) contracts.JobResult {
	t.Helper()
	keys, _, err := j.Plan(context.Background(), "2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	return j.Run(context.Background(), "2026-11-09", keys)
}

func TestIntradayUpsertSameRow(t *testing.T) {
	t.Parallel()
	br := &snapBroker{bid: new(153.40), ask: new(153.44)}
	st := newSlotStore()
	clk := &stepClock{t: time.Date(2026, 11, 9, 15, 5, 0, 0, time.UTC)} // 10:05 ET
	j := newIntraday(t, br, st, clk)
	if res := runIntraday(t, j); res.Err != nil || res.Usable != 1 {
		t.Fatalf("first run %+v", res)
	}
	br.bid, br.ask = new(154.00), new(154.10)
	clk.set(time.Date(2026, 11, 9, 15, 35, 0, 0, time.UTC))
	if res := runIntraday(t, j); res.Err != nil || res.Usable != 1 {
		t.Fatalf("second run %+v", res)
	}
	if len(st.rows) != 1 {
		t.Fatalf("one row per pair and day, got %d", len(st.rows))
	}
	for k, r := range st.rows {
		if r.Rate != "154.05" || !r.QuotedAt.Equal(clk.Now()) || r.RateDay.Format(dayLayout) != "2026-11-09" {
			t.Errorf("row %s = %+v", k, r)
		}
		if st.by[k] != "fx_intraday:2026-11-09:1030" {
			t.Errorf("written_by %q", st.by[k])
		}
	}
	if got := br.asked[0][0]; got.SecType != "CASH" || got.Exchange != "IDEALPRO" {
		t.Errorf("contract asked %+v", got)
	}
}

func TestIntradayEndOfDayFinal(t *testing.T) {
	t.Parallel()
	br := &snapBroker{bid: new(153.40), ask: new(153.44)}
	st := newSlotStore()
	clk := &stepClock{t: time.Date(2026, 11, 9, 15, 5, 0, 0, time.UTC)}
	j := newIntraday(t, br, st, clk)
	runIntraday(t, j)
	eod := stored("2026-11-09", "153.2150")
	eod.QuotedAt = clk.Now()
	if _, err := st.UpsertFxRates(context.Background(), []contracts.FxRate{eod}, "fx_refresh:2026-11-09"); err != nil {
		t.Fatal(err)
	}
	br.bid, br.ask = new(160.0), new(160.2)
	clk.set(time.Date(2026, 11, 9, 22, 5, 0, 0, time.UTC))
	res := runIntraday(t, j)
	if res.Err != nil {
		t.Fatalf("run %+v", res)
	}
	for _, r := range st.rows {
		if r.Rate != "153.2150" {
			t.Fatalf("the end-of-day value was overwritten: %s", r.Rate)
		}
	}
}

func TestIntradayEndOfDayEqualValueStillFinal(t *testing.T) {
	t.Parallel()
	br := &snapBroker{bid: new(153.0), ask: new(153.0)}
	st := newSlotStore()
	clk := &stepClock{t: time.Date(2026, 11, 9, 15, 5, 0, 0, time.UTC)}
	j := newIntraday(t, br, st, clk)
	runIntraday(t, j)
	eod := stored("2026-11-09", "153")
	if _, err := st.UpsertFxRates(context.Background(), []contracts.FxRate{eod}, "fx_refresh:2026-11-09"); err != nil {
		t.Fatal(err)
	}
	br.bid, br.ask = new(170.0), new(170.0)
	runIntraday(t, j)
	for _, r := range st.rows {
		if r.Rate != "153" {
			t.Fatalf("rate %s", r.Rate)
		}
	}
}

func TestIntradayQuotedAtRecorded(t *testing.T) {
	t.Parallel()
	br := &snapBroker{bid: new(150.0), ask: new(151.0)}
	st := newSlotStore()
	// 23:10 ET on 11-09 is 04:10 UTC on 11-10: the row is the day of the zone, the instant is the clock's.
	now := time.Date(2026, 11, 10, 4, 10, 0, 0, time.UTC)
	j := newIntraday(t, br, st, &stepClock{t: now})
	if res := runIntraday(t, j); res.Err != nil {
		t.Fatal(res.Err)
	}
	for _, r := range st.rows {
		if !r.QuotedAt.Equal(now) || r.RateDay.Format(dayLayout) != "2026-11-09" || r.Rate != "150.5" {
			t.Fatalf("row %+v", r)
		}
	}
}

func TestIntradayIntervalFromConfig(t *testing.T) {
	t.Parallel()
	raw := strings.Replace(string(intradayBytes), "interval_minutes = 30", "interval_minutes = 15", 1)
	j, err := buildIntraday([]byte(raw), &snapBroker{}, newSlotStore(), &stepClock{})
	if err != nil {
		t.Fatal(err)
	}
	if every, span := j.Repeat(); every != 15*time.Minute || span != 360*time.Minute {
		t.Errorf("Repeat = %v %v", every, span)
	}
	keys, _, err := j.Plan(context.Background(), "2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 25 { // 09:30 to 15:30 every 15 minutes
		t.Fatalf("keys %d, want 25", len(keys))
	}
	tests := []struct {
		subject string
		want    time.Time
	}{
		{"USDJPY@0930", time.Date(2026, 11, 9, 14, 30, 0, 0, time.UTC)},
		{"USDJPY@1015", time.Date(2026, 11, 9, 15, 15, 0, 0, time.UTC)},
		{"USDJPY@1530", time.Date(2026, 11, 9, 20, 30, 0, 0, time.UTC)},
	}
	for _, tc := range tests {
		at, ok := j.KeyDueAt("2026-11-09", tc.subject)
		if !ok || !at.Equal(tc.want) {
			t.Errorf("KeyDueAt(%s) = %v %v, want %v", tc.subject, at, ok, tc.want)
		}
	}
	if _, ok := j.KeyDueAt("2026-11-09", "USDJPY@1010"); ok {
		t.Error("a label off the interval is a slot")
	}
}

// TestIntradayEverySlotRefreshes walks the clock over three slots as the reconciler does: each key runs once its
// slot comes, so the job refreshes the row at every slot, not once a day.
func TestIntradayEverySlotRefreshes(t *testing.T) {
	t.Parallel()
	br := &snapBroker{}
	st := newSlotStore()
	clk := &stepClock{}
	j, err := buildIntraday(intradayBytes, br, st, clk)
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := j.Plan(context.Background(), "2026-11-09")
	if err != nil {
		t.Fatal(err)
	}
	present := map[contracts.ExpectedKey]bool{}
	steps := []struct {
		utc      time.Time
		bid, ask float64
		rate, by string
	}{
		{time.Date(2026, 11, 9, 14, 30, 0, 0, time.UTC), 153.0, 153.2, "153.1", "fx_intraday:2026-11-09:0930"},
		{time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC), 154.0, 154.2, "154.1", "fx_intraday:2026-11-09:1000"},
		{time.Date(2026, 11, 9, 15, 30, 0, 0, time.UTC), 155.0, 155.2, "155.1", "fx_intraday:2026-11-09:1030"},
	}
	for i, s := range steps {
		clk.set(s.utc)
		br.bid, br.ask = new(s.bid), new(s.ask)
		for _, k := range keys {
			at, _ := j.KeyDueAt("2026-11-09", k.SubjectKey)
			if present[k] || at.After(s.utc) {
				continue
			}
			res := j.Run(context.Background(), "2026-11-09", []contracts.ExpectedKey{k})
			if res.Err != nil || res.Usable != 1 {
				t.Fatalf("step %d key %s: %+v", i, k.SubjectKey, res)
			}
			present[k] = true
		}
		if len(br.asked) != i+1 {
			t.Fatalf("step %d: %d snapshots, want one per slot", i, len(br.asked))
		}
		for k, r := range st.rows {
			if r.Rate != s.rate || !r.QuotedAt.Equal(s.utc) || st.by[k] != s.by {
				t.Fatalf("step %d: row %+v by %s", i, r, st.by[k])
			}
		}
	}
}

func TestIntradayKeyOutsideItsDay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		now     time.Time
		subject string
		kind    contracts.ErrorKind // empty: no error
		asked   int
	}{
		{"past day", time.Date(2026, 11, 10, 15, 0, 0, 0, time.UTC), "USDJPY@1000", contracts.NoValue, 0},
		{"slot not come", time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC), "USDJPY@1030", "", 0},
		{"unknown pair", time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC), "EURUSD@1000", contracts.Permanent, 0},
		{"bare pair", time.Date(2026, 11, 9, 15, 0, 0, 0, time.UTC), "USDJPY", contracts.Permanent, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			br := &snapBroker{bid: new(1.0), ask: new(1.0)}
			st := newSlotStore()
			j := newIntraday(t, br, st, &stepClock{t: tc.now})
			res := j.Run(context.Background(), "2026-11-09", []contracts.ExpectedKey{{DatasetID: datasetID, SubjectKey: tc.subject}})
			if tc.kind == "" && (res.Err != nil || res.Usable != 0) {
				t.Fatalf("res %+v", res)
			}
			if tc.kind != "" && (res.Err == nil || res.Err.Kind() != tc.kind) {
				t.Fatalf("res %+v, want %s", res, tc.kind)
			}
			if len(br.asked) != tc.asked || len(st.rows) != 0 {
				t.Fatalf("asked %d rows %d", len(br.asked), len(st.rows))
			}
		})
	}
}

func TestIntradayNewPairByConfigOnly(t *testing.T) {
	t.Parallel()
	raw := string(intradayBytes) + `
[[pair]]
pair = "USDCNH"
base = "USD"
quote = "CNH"
sec_type = "CASH"
symbol = "USD"
exchange = "IDEALPRO"
currency = "CNH"
intraday = true

[[pair]]
pair = "EURUSD"
base = "EUR"
quote = "USD"
sec_type = "CASH"
symbol = "EUR"
exchange = "IDEALPRO"
currency = "USD"
intraday = false
`
	br := &snapBroker{bid: new(7.1), ask: new(7.3)}
	st := newSlotStore()
	jb, err := buildIntraday([]byte(raw), br, st, &stepClock{t: time.Date(2026, 11, 9, 15, 5, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if res := runIntraday(t, jb); res.Err != nil || res.Usable != 1 {
		t.Fatalf("result %+v", res)
	}
	if len(br.asked) != 1 || len(br.asked[0]) != 1 || br.asked[0][0].Currency != "CNH" {
		t.Fatalf("asked %+v", br.asked)
	}
	for _, r := range st.rows {
		if r.Pair != "USDCNH" || r.Rate != "7.2" {
			t.Fatalf("row %+v", r)
		}
	}
}

func TestIntradayBadQuotes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		bid, ask *float64
		err      error
		kind     contracts.ErrorKind
	}{
		{"no ask", new(1.0), nil, nil, contracts.Retryable},
		{"zero bid", new(0.0), new(1.0), nil, contracts.Retryable},
		{"crossed", new(2.0), new(1.0), nil, contracts.Retryable},
		{"broker down", nil, nil, errors.New("down"), contracts.Retryable},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			st := newSlotStore()
			j := newIntraday(t, &snapBroker{bid: tc.bid, ask: tc.ask, err: tc.err}, st, &stepClock{t: time.Date(2026, 11, 9, 15, 5, 0, 0, time.UTC)})
			res := runIntraday(t, j)
			if res.Err == nil || res.Err.Kind() != tc.kind || len(st.rows) != 0 {
				t.Fatalf("res %+v rows %d", res, len(st.rows))
			}
		})
	}
}

// covers: A4
func TestIntradaySnapshotCarriesConID(t *testing.T) {
	t.Parallel()
	br := &snapBroker{bid: new(153.40), ask: new(153.44)}
	clk := &stepClock{t: time.Date(2026, 11, 9, 16, 0, 0, 0, time.UTC)}
	j := newIntraday(t, br, newSlotStore(), clk)
	if res := runIntraday(t, j); res.Err != nil {
		t.Fatalf("run: %v", res.Err)
	}
	if len(br.asked) == 0 {
		t.Fatal("no snapshot was requested")
	}
	for _, call := range br.asked {
		for _, c := range call {
			if c.ConID == 0 {
				t.Errorf("snapshot asked for %s/%s with con_id 0; the contract must be resolved first", c.Symbol, c.Currency)
			}
		}
	}
}
