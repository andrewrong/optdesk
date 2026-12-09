package main

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/recon"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/reconbars"
	"github.com/andrewrong/optdesk/internal/jobs/underlyingresolve"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	reconstore "github.com/andrewrong/optdesk/internal/store/recon"
	"github.com/andrewrong/optdesk/internal/store/underlying"
)

// The jobs that run once per market (market_instances.go): one instance per declared market, each planning only the
// subjects of its own calendar.

type noResolver struct{ store.InstrumentResolver }

type pendingSettler struct {
	underlying.Settler
	rows []underlying.Row
}

func (s pendingSettler) Pending(context.Context, time.Time) ([]underlying.Row, error) {
	return s.rows, nil
}

func subjectsOf(t *testing.T, j contracts.Job) []string {
	t.Helper()
	keys, _, err := j.Plan(t.Context(), "2026-11-06")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, k := range keys {
		out = append(out, k.SubjectKey)
	}
	return out
}

func slotOf(t *testing.T, j contracts.Job) (cal string, offset time.Duration) {
	t.Helper()
	s, ok := j.(runner.Scheduled)
	if !ok {
		t.Fatalf("%s has no schedule", j.ID())
	}
	cal, _, _, offset = s.Schedule()
	return cal, offset
}

// covers: A1
func TestMarketJobInstancesPlanOwnSubjects(t *testing.T) {
	t.Parallel()
	now := fakeClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	entries := []jobs.WatchEntry{
		{Issuer: "AAPL", Market: "US", Contract: broker.Contract{SecType: "STK", Symbol: "AAPL", Exchange: "SMART", Currency: "USD"}},
		{Issuer: "edinet:7203", Market: "JP", Contract: broker.Contract{SecType: "STK", Symbol: "7203", Exchange: "TSEJ", Currency: "JPY"}},
	}
	t.Run("bars_refresh", func(t *testing.T) {
		t.Parallel()
		got := map[string][]string{}
		for _, m := range marketsOf("bars_refresh") {
			j, err := barsrefresh.New(unreachableBroker{}, unreachableHistory{}, noResolver{}, noBarStore{}, noBarStore{}, entries, now)
			if err != nil {
				t.Fatal(err)
			}
			if j, err = barsrefresh.WithMarket(j, m); err != nil {
				t.Fatal(err)
			}
			got[j.ID()] = subjectsOf(t, j)
		}
		us, jp := got["bars_refresh"], got["bars_refresh_jp"]
		if !slices.Contains(us, "AAPL") || !slices.Contains(us, "index:SPX") || slices.Contains(us, "edinet:7203") || slices.Contains(us, "index:N225") {
			t.Errorf("bars_refresh plans %v", us)
		}
		if !slices.Contains(jp, "edinet:7203") || !slices.Contains(jp, "index:N225") || slices.Contains(jp, "AAPL") || slices.Contains(jp, "index:SPX") {
			t.Errorf("bars_refresh_jp plans %v", jp)
		}
	})
	t.Run("underlying_resolve", func(t *testing.T) {
		t.Parallel()
		rows := []underlying.Row{{Key: "US:AAPL", Market: "US"}, {Key: "JP:7203", Market: "JP"}}
		got := map[string][]string{}
		for _, m := range marketsOf("underlying_resolve") {
			j, err := underlyingresolve.New(unreachableBroker{}, pendingSettler{rows: rows}, now)
			if err != nil {
				t.Fatal(err)
			}
			if j, err = underlyingresolve.WithMarket(j, m); err != nil {
				t.Fatal(err)
			}
			got[j.ID()] = subjectsOf(t, j)
			cal, off := slotOf(t, j)
			if cal != m.Calendar || off != 45*time.Minute {
				t.Errorf("%s schedule %s %v", j.ID(), cal, off)
			}
		}
		if !slices.Equal(got["underlying_resolve"], []string{"US:AAPL"}) || !slices.Equal(got["underlying_resolve_jp"], []string{"JP:7203"}) {
			t.Errorf("plans %v", got)
		}
	})
}

// allMarketInstances builds every instance of bars_refresh, recon_bars and underlying_resolve from the declaration.
func allMarketInstances(t *testing.T) []contracts.Job {
	t.Helper()
	now := fakeClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)}
	var out []contracts.Job
	for _, m := range marketsOf("bars_refresh") {
		j, err := barsrefresh.New(unreachableBroker{}, unreachableHistory{}, noResolver{}, noBarStore{}, noBarStore{}, nil, now)
		if err != nil {
			t.Fatal(err)
		}
		if j, err = barsrefresh.WithMarket(j, m); err != nil {
			t.Fatal(err)
		}
		out = append(out, j)
	}
	for _, m := range marketsOf("recon_bars") {
		j, err := reconbars.New(struct{ sources.BarSource }{}, noResolver{}, noBarStore{}, struct{ reconstore.Writer }{}, recon.Compare, nil, now)
		if err != nil {
			t.Fatal(err)
		}
		if j, err = reconbars.WithMarket(j, m); err != nil {
			t.Fatal(err)
		}
		out = append(out, j)
	}
	for _, m := range marketsOf("underlying_resolve") {
		j, err := underlyingresolve.New(unreachableBroker{}, pendingSettler{}, now)
		if err != nil {
			t.Fatal(err)
		}
		if j, err = underlyingresolve.WithMarket(j, m); err != nil {
			t.Fatal(err)
		}
		out = append(out, j)
	}
	return out
}

func slotsOf(t *testing.T, js []contracts.Job) []runner.Slot {
	t.Helper()
	var out []runner.Slot
	for _, j := range js {
		s, ok := j.(runner.Scheduled)
		if !ok {
			t.Fatalf("%s has no schedule", j.ID())
		}
		cal, anchor, zone, off := s.Schedule()
		out = append(out, runner.Slot{JobID: j.ID(), CalendarID: cal, Anchor: anchor, Zone: zone, Offset: off})
	}
	return out
}

// covers: A2
func TestClosedMarketDoesNotRunOrBlockOther(t *testing.T) {
	t.Parallel()
	// Monday 2026-11-23: Labour Thanksgiving Day, Tokyo is closed; New York is open.
	cal := closedOn{cgMarketSessions{}, "XTKS", "2026-11-23"}
	starts, err := sched.NextStarts(t.Context(), cal, slotsOf(t, allMarketInstances(t)), time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range starts {
		ids = append(ids, s.JobID)
	}
	want := []string{"bars_refresh", "recon_bars", "underlying_resolve"}
	if !slices.Equal(slices.Sorted(slices.Values(ids)), want) {
		t.Fatalf("starts on the Tokyo holiday %v, want only %v", ids, want)
	}
	// The next day both markets are open and every instance starts.
	starts, err = sched.NextStarts(t.Context(), cal, slotsOf(t, allMarketInstances(t)), time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), 1)
	if err != nil || len(starts) != 6 {
		t.Fatalf("starts %v err %v, want all six instances", starts, err)
	}
}

// closedOn is a calendar with one calendar's day made a non-session.
type closedOn struct {
	cgMarketSessions
	calendar string
	day      contracts.Day
}

func (c closedOn) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	s, err := c.cgMarketSessions.Session(ctx, id, day)
	if id == c.calendar && day == c.day {
		s.IsSession = false
	}
	return s, err
}

// covers: A3
func TestMarketUpstreamIsolation(t *testing.T) {
	t.Parallel()
	locks := shared.NewJobLocks()
	var plans = map[string][]string{}
	rows := []underlying.Row{{Key: "US:AAPL", Market: "US"}, {Key: "JP:7203", Market: "JP"}}
	for _, m := range marketsOf("underlying_resolve") {
		j, err := underlyingresolve.New(unreachableBroker{}, pendingSettler{rows: rows}, fakeClock{time.Date(2026, 11, 6, 22, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
		j, _ = underlyingresolve.WithMarket(j, m)
		if m.Calendar == "XNYS" {
			// The US instance is running, and its run fails: the broker is down.
			unlock, ok := locks.TryLock(j.ID())
			if !ok {
				t.Fatal("the US instance cannot be locked")
			}
			defer unlock()
			keys, _, _ := j.Plan(t.Context(), "2026-11-06")
			if res := j.Run(t.Context(), "2026-11-06", keys); res.Err == nil {
				t.Fatal("the US run did not fail")
			}
			continue
		}
		if unlock, ok := locks.TryLock(j.ID()); !ok {
			t.Fatalf("%s is locked while only the US instance runs", j.ID())
		} else {
			defer unlock()
		}
		plans[j.ID()] = subjectsOf(t, j)
	}
	if !slices.Equal(plans["underlying_resolve_jp"], []string{"JP:7203"}) {
		t.Fatalf("the JP instance plans %v after the US one failed", plans)
	}
}

// covers: A6
func TestJobPagesListMarketInstances(t *testing.T) {
	t.Parallel()
	cal := cgMarketSessions{}
	starts, err := sched.NextStarts(t.Context(), cal, slotsOf(t, allMarketInstances(t)), time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), 1)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{ // the start in the local time of the market, from the schedule of the job itself
		"bars_refresh": "16:10", "bars_refresh_jp": "15:40", "recon_bars": "16:30", "recon_bars_jp": "16:00",
		"underlying_resolve": "16:45", "underlying_resolve_jp": "16:15",
	}
	zones := map[string]string{"bars_refresh": "America/New_York", "recon_bars": "America/New_York", "underlying_resolve": "America/New_York"}
	health := dataHealthJobs()
	for _, st := range starts {
		j := dataHealthJobOf(t, health, st.JobID)
		if j.DueAt != want[st.JobID] {
			t.Errorf("data health %s DueAt %q, want %q", st.JobID, j.DueAt, want[st.JobID])
		}
		if _, ok := jobRowOf(st.JobID); !ok {
			t.Errorf("the job console lacks %s", st.JobID)
		}
		zone := "Asia/Tokyo"
		if z := zones[st.JobID]; z != "" {
			zone = z
		}
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		if got := st.At.In(loc).Format("15:04"); got != want[st.JobID] {
			t.Errorf("%s starts at %s local, the pages say %s", st.JobID, got, want[st.JobID])
		}
	}
	if len(starts) != 6 {
		t.Fatalf("%d starts, want 6", len(starts))
	}
	if j := dataHealthJobOf(t, health, "bars_refresh_jp"); j.Calendar != "XTKS" {
		t.Errorf("bars_refresh_jp calendar %q", j.Calendar)
	}
}
