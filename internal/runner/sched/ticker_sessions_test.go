package sched

import (
	"context"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// countingCal counts the Session calls by calendar and day.
type countingCal struct {
	fakeCal
	mu    sync.Mutex
	calls map[string]int
}

func (c *countingCal) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	c.mu.Lock()
	c.calls[id+" "+string(day)]++
	c.mu.Unlock()
	return c.fakeCal.Session(ctx, id, day)
}

// minuteJob starts every minute of a session day from midnight UTC.
type minuteJob struct{ tickerJob }

func (j minuteJob) Rules() runner.JobRules {
	r := j.tickerJob.Rules()
	r.Every, r.Span = time.Minute, 24*time.Hour-time.Minute
	return r
}

// covers: A4
func TestRefreshSessionCallsBounded(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cal := &countingCal{fakeCal: tickerCal(), calls: map[string]int{}}
	h.jobs = []contracts.Job{
		minuteJob{tickerJob{id: "quotes"}},
		minuteJob{tickerJob{id: "marks", closeOff: time.Hour}},
	}
	h.s = New(h.fence, h.led, h.ops, cal, h.clk, h.rec, nil, h.jobs, nil, h.exe)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = h.s.Run(ctx) }()
	h.until("put")

	cal.mu.Lock()
	calls := maps.Clone(cal.calls)
	cal.mu.Unlock()
	if len(calls) == 0 {
		t.Fatal("no Session call")
	}
	for key, n := range calls {
		if n > 1 {
			t.Errorf("%s: %d Session calls in one refresh, want at most 1", key, n)
		}
	}
	got := h.led.last()
	want := []struct {
		id        string
		next, end time.Time
	}{
		{"quotes", utc("2025-11-26T14:01:00Z"), utc("2025-11-26T21:00:00Z")},
		{"marks", utc("2025-11-26T14:01:00Z"), utc("2025-11-26T22:00:00Z")},
	}
	if len(got) != len(want) {
		t.Fatalf("states = %+v", got)
	}
	for i, w := range want {
		if g := got[i]; g.JobID != w.id || !g.NextStart.Equal(w.next) || !g.WindowEnd.Equal(w.end) {
			t.Errorf("state %d = %+v, want %+v", i, g, w)
		}
	}
}
