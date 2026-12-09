package main

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/jobs/fxrefresh"
	jobshared "github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/store/completeness"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/dividendcapture"
	"github.com/andrewrong/optdesk/internal/jobs/earningsrefresh"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/fundkey"
)

// The event jobs run once per market (market_instances.go): earnings_refresh and dividend_capture, one instance per
// market, each asking only the source and the names of its own market.

var eventWatch = []jobs.WatchEntry{
	{Issuer: "cik:0000320193", Market: "US", Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", Exchange: "SMART", Currency: "USD", ConID: 265598}},
	{Issuer: "edinet:E02144", Market: "JP", Contract: broker.Contract{SecType: "STK", Symbol: "7203", Exchange: "TSEJ", Currency: "JPY", ConID: 14321}},
}

// fetchCountSource is an earnings source that counts its Fetch calls.
type fetchCountSource struct {
	mu sync.Mutex
	n  int
}

func (s *fetchCountSource) Fetch(context.Context) ([]sources.EarningsListing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.n++
	return nil, nil
}

func (s *fetchCountSource) fetches() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n
}

// askedRef is a reference client that records the con ids it was asked.
type askedRef struct {
	mu    sync.Mutex
	asked []int64
}

func (r *askedRef) Dividends(_ context.Context, cs []broker.Contract) ([]broker.DividendProjection, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]broker.DividendProjection, len(cs))
	for i, c := range cs {
		r.asked = append(r.asked, c.ConID)
		out[i].Contract = c
	}
	return out, nil
}

func (*askedRef) Close() error { return nil }

type eventResolver struct{ store.InstrumentResolver }

func (eventResolver) ResolveInstrument(_ context.Context, k store.Identifier, _ store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	var n int64
	for _, c := range k.Value {
		n = n*10 + int64(c-'0')
	}
	return n, nil
}

// eventDividends keeps the rows written through UpsertDividends.
type eventDividends struct {
	mu   sync.Mutex
	rows []contracts.DividendExpectation
}

func (m *eventDividends) InsertDividend(context.Context, contracts.DividendExpectation) error {
	return nil
}

func (m *eventDividends) Dividends(context.Context, int, contracts.Day, contracts.Day) ([]contracts.DividendExpectation, error) {
	return nil, nil
}

func (m *eventDividends) UpsertDividends(_ context.Context, rows []contracts.DividendExpectation, _ string) (fundkey.WriteCount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = append(m.rows, rows...)
	return fundkey.WriteCount{Written: len(rows)}, nil
}

func (m *eventDividends) ReplayDividends(ctx context.Context, rows []contracts.DividendExpectation, by string) (fundkey.WriteCount, error) {
	return m.UpsertDividends(ctx, rows, by)
}

// covers: A1
func TestEventJobsPerMarket(t *testing.T) {
	t.Parallel()
	t.Run("earnings_refresh", func(t *testing.T) {
		t.Parallel()
		ms := marketsOf("earnings_refresh")
		if len(ms) != 2 || ms[0].ID != "earnings_refresh" || ms[1].ID != "earnings_refresh_jp" {
			t.Fatalf("earnings_refresh instances %+v, want earnings_refresh and earnings_refresh_jp", ms)
		}
		for _, m := range ms {
			checkEarningsInstance(t, m)
		}
	})
	t.Run("dividend_capture", func(t *testing.T) {
		t.Parallel()
		ms := marketsOf("dividend_capture")
		if len(ms) != 2 || ms[0].ID != "dividend_capture" || ms[1].ID != "dividend_capture_jp" {
			t.Fatalf("dividend_capture instances %+v, want dividend_capture and dividend_capture_jp", ms)
		}
		for _, m := range ms {
			checkDividendInstance(t, m)
		}
	})
}

var (
	eventNow = fakeClock{time.Date(2026, 11, 9, 21, 30, 0, 0, time.UTC)}
	eventDay = contracts.Day("2026-11-09")
)

// planAndRun plans the day of the instance, which must plan one key, and runs it.
func planAndRun(t *testing.T, j contracts.Job) {
	t.Helper()
	keys, _, err := j.Plan(t.Context(), eventDay)
	if err != nil || len(keys) != 1 {
		t.Fatalf("%s plans %v err %v, want one key", j.ID(), keys, err)
	}
	if res := j.Run(t.Context(), eventDay, keys); res.Err != nil {
		t.Fatalf("%s run: %v", j.ID(), res.Err)
	}
}

func checkEarningsInstance(t *testing.T, m jobshared.Market) {
	t.Helper()
	us, jp, mem := &fetchCountSource{}, &fetchCountSource{}, &memEvents{}
	j, err := earningsrefresh.New(map[string]sources.EarningsSource{"US": us, "JP": jp}, mem, mem, eventWatch, eventNow)
	if err != nil {
		t.Fatal(err)
	}
	if j, err = earningsrefresh.WithMarket(j, m); err != nil {
		t.Fatal(err)
	}
	planAndRun(t, j)
	own, other, issuer, market := us, jp, "cik:0000320193", "US"
	if m.ID == "earnings_refresh_jp" {
		own, other, issuer, market = jp, us, "edinet:E02144", "JP"
	}
	if own.fetches() != 1 || other.fetches() != 0 {
		t.Errorf("%s fetched own source %d times and the other market's %d times", m.ID, own.fetches(), other.fetches())
	}
	if len(mem.rows) != 1 || mem.rows[0].Issuer != issuer || string(mem.rows[0].Market) != market {
		t.Errorf("%s wrote %+v, want one row of %s", m.ID, mem.rows, issuer)
	}
}

func checkDividendInstance(t *testing.T, m jobshared.Market) {
	t.Helper()
	ref, w := &askedRef{}, &eventDividends{}
	j, err := dividendcapture.New(ref, eventResolver{}, w, w, eventWatch, eventNow)
	if err != nil {
		t.Fatal(err)
	}
	if j, err = dividendcapture.WithMarket(j, m); err != nil {
		t.Fatal(err)
	}
	planAndRun(t, j)
	want, issuer := []int64{265598}, "cik:0000320193"
	if m.ID == "dividend_capture_jp" {
		want, issuer = []int64{14321}, "edinet:E02144"
	}
	if !slices.Equal(ref.asked, want) {
		t.Errorf("%s asked con ids %v, want %v", m.ID, ref.asked, want)
	}
	if len(w.rows) != 1 || w.rows[0].Issuer != issuer {
		t.Errorf("%s wrote %+v, want one row of %s", m.ID, w.rows, issuer)
	}
}

// covers: A5
// No-Red: the production wiring is in the commits before; this test pins it (instances registered, listed on the
// pages, the fx jobs scheduled on the union calendar).
func TestEventAndFxJobsWired(t *testing.T) {
	t.Parallel()
	health := dataHealthJobs()
	for _, id := range []string{"earnings_refresh_jp", "dividend_capture_jp"} {
		if !slices.Contains(familyIDs(), id) {
			t.Errorf("%s is no registered family", id)
		}
		if _, ok := jobRowOf(id); !ok {
			t.Errorf("the job console lacks %s", id)
		}
		if j := dataHealthJobOf(t, health, id); j.Calendar != "XTKS" || j.Zone != "Asia/Tokyo" {
			t.Errorf("data health %s calendar %q zone %q, want XTKS in Tokyo", id, j.Calendar, j.Zone)
		}
	}
	const union = "XNYS+XTKS"
	if j := dataHealthJobOf(t, health, "fx_refresh"); j.Calendar != union {
		t.Errorf("data health lists fx_refresh on %q, want the union %q", j.Calendar, union)
	}

	// The built fx jobs are scheduled on the union, and a day only Tokyo trades still has its start.
	d := newDeps()
	f := jobFactory{d: d, cal: jobsharedUnion(closedOn{cgMarketSessions{}, "XNYS", "2026-11-04"})}
	fx, err := fxrefresh.New(unreachableBroker{}, unreachableHistory{}, fxStore{}, fxStore{}, fakeClock{time.Date(2026, 11, 4, 22, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	if fx, err = f.fxCalendars(fx); err != nil {
		t.Fatal(err)
	}
	starts, err := sched.NextStarts(t.Context(), f.cal, slotsOf(t, []contracts.Job{fx}), time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC), 1)
	if err != nil || len(starts) != 1 || starts[0].JobID != "fx_refresh" {
		t.Fatalf("starts %v err %v, want fx_refresh once on the day only Tokyo trades", starts, err)
	}
	cs, err := catchUpContracts(t.Context(), quietLog(), f.cal, nil)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(cs, func(c completeness.Contract) bool { return c.Dataset == "obs.fx_rate" })
	if i < 0 || !slices.Contains(c0Sessions(cs[i], "2026-11-04"), "2026-11-04") {
		t.Errorf("the fx contract does not expect 2026-11-04, a day only Tokyo trades")
	}
}

// fxStore is a store of no rates.
type fxStore struct{}

func (fxStore) InsertFxRates(context.Context, []contracts.FxRate) (int, error) { return 0, nil }

func (fxStore) FxRates(context.Context, string, contracts.Day, contracts.Day) ([]contracts.FxRate, error) {
	return nil, nil
}

func (fxStore) LatestFxRate(context.Context, string, contracts.Day) (contracts.FxRate, bool, error) {
	return contracts.FxRate{}, false, nil
}

func c0Sessions(c completeness.Contract, day completeness.ObservationDay) []string {
	var out []string
	for _, d := range c.Expected.Calendar.Sessions(day, day) {
		out = append(out, string(d))
	}
	return out
}

func jobsharedUnion(c clock.Calendar) clock.Calendar { return jobshared.UnionCalendar(c) }
