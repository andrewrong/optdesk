package main

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/computefigures"
	"github.com/andrewrong/optdesk/internal/jobs/ivhistory"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/readingkey"
)

// memIvReadings is a reading store that keeps what is upserted, by subject and day.
type memIvReadings struct {
	mu   sync.Mutex
	rows []contracts.ReadingRecord
}

func (s *memIvReadings) LatestReadings(_ context.Context, name, kind, subject string, _, _ contracts.Day) ([]contracts.ReadingRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []contracts.ReadingRecord
	for _, r := range s.rows {
		if r.Name == name && r.SubjectKind == kind && r.Subject == subject {
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *memIvReadings) InsertReadings(ctx context.Context, rows []contracts.ReadingRecord) (int, error) {
	n, err := s.UpsertReadings(ctx, rows)
	return n.Written, err
}

func (s *memIvReadings) UpsertReadings(_ context.Context, rows []contracts.ReadingRecord) (readingkey.WriteCount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range rows {
		i := slices.IndexFunc(s.rows, func(x contracts.ReadingRecord) bool {
			return x.Subject == r.Subject && x.Day.Equal(r.Day.Time)
		})
		if i >= 0 {
			s.rows[i] = r
			continue
		}
		s.rows = append(s.rows, r)
	}
	return readingkey.WriteCount{Written: len(rows)}, nil
}

func (s *memIvReadings) Close() error { return nil }

func (s *memIvReadings) okToday(subject, day string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.rows, func(r contracts.ReadingRecord) bool {
		return r.Subject == subject && r.Day.Format("2006-01-02") == day && string(r.State) == "ok"
	})
}

// lateHistory answers a bar of the day for every symbol except those in late.
type lateHistory struct {
	mu   sync.Mutex
	late map[string]bool
	asks []string
}

func (h *lateHistory) Bars(_ context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asks = append(h.asks, q.Contract.Symbol)
	if h.late[q.Contract.Symbol] {
		return []broker.Bar{{Day: "2026-12-10", Close: "0.25"}}, nil
	}
	return []broker.Bar{{Day: "2026-12-10", Close: "0.25"}, {Day: "2026-12-11", Close: "0.27"}}, nil
}
func (*lateHistory) Close() error { return nil }

// ivMarketFactory builds iv_history over a stored list of two Japanese and one US name, with the clock at 16:25 in Tokyo.
func ivMarketFactory(rd *memIvReadings) jobFactory {
	jp := func(sym string, id int64) jobs.WatchEntry {
		return jobs.WatchEntry{Market: "JP", Contract: broker.Contract{SecType: "STK", Symbol: sym, Exchange: "TSEJ", Currency: "JPY", ConID: id}}
	}
	us := jobs.WatchEntry{Market: "US", Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", Exchange: "SMART", Currency: "USD", ConID: 265598}}
	f := jobFactory{
		clk:     fakeClock{time.Date(2026, 12, 11, 7, 25, 0, 0, time.UTC)},
		compute: computefigures.ComputeStores{Readings: store.ReadingStore(rd)},
	}.withList(listRowsOf(jp("7974", 1), jp("8058", 2), us)...)
	f.d.withIvHistoryMarket = testMarket(ivhistory.WithMarket)
	return f
}

func runIvInstance(t *testing.T, f jobFactory, h broker.HistoryClient, id string) contracts.JobResult {
	t.Helper()
	m, ok := marketOfInstance(jobIvHistory, id)
	if !ok {
		t.Fatalf("no instance %s", id)
	}
	j, err := f.ivHistoryFor(h, listedBroker(), m)
	if err != nil {
		t.Fatal(err)
	}
	keys, _, err := j.Plan(context.Background(), "2026-12-11")
	if err != nil {
		t.Fatal(err)
	}
	return j.Run(context.Background(), "2026-12-11", keys)
}

// covers: A4
func TestIvHistoryJpLateBarRetried(t *testing.T) {
	t.Parallel()
	rd := &memIvReadings{}
	f := ivMarketFactory(rd)
	h := &lateHistory{late: map[string]bool{"7974": true}}
	res := runIvInstance(t, f, h, "iv_history_jp")
	if !rd.okToday("8058", "2026-12-11") || !rd.okToday("N225", "2026-12-11") {
		t.Fatalf("the names with a bar are not stored: %+v", rd.rows)
	}
	if rd.okToday("7974", "2026-12-11") || res.Usable >= res.Returned {
		t.Fatalf("the late name counts as done: %+v rows %d", res, len(rd.rows))
	}
	h.late = nil
	runIvInstance(t, f, h, "iv_history_jp")
	if !rd.okToday("7974", "2026-12-11") {
		t.Fatalf("the late name is not stored on the retry: %+v", rd.rows)
	}
}

// covers: A5
func TestIvHistoryUsKeepsUsSubjects(t *testing.T) {
	t.Parallel()
	rd := &memIvReadings{}
	h := &lateHistory{}
	runIvInstance(t, ivMarketFactory(rd), h, "iv_history")
	for _, want := range []string{"AAPL", "SPY", "QQQ", "SPX", "NDX", "RUT", "XSP", "DJX", "IWM", "DIA"} {
		if !slices.Contains(h.asks, want) {
			t.Errorf("the US instance does not collect %s", want)
		}
	}
	for _, not := range []string{"7974", "8058", "N225"} {
		if slices.Contains(h.asks, not) {
			t.Errorf("the US instance collects %s", not)
		}
	}
}
