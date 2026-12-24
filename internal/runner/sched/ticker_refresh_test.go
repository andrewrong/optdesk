package sched

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

// total is the number of Session calls so far.
func (c *countingCal) total() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, v := range c.calls {
		n += v
	}
	return n
}

// turnTicker is a ticker that is not Run: the test hands the worker's turns to runTurn itself.
func turnTicker(t *testing.T, jobs ...contracts.Job) (*harness, *ticker, *countingCal) {
	t.Helper()
	h := newHarness(t)
	cal := &countingCal{fakeCal: tickerCal(), calls: map[string]int{}}
	tk := New(h.fence, h.led, h.ops, cal, h.clk, h.rec, nil, jobs, nil, h.exe).(*ticker)
	return h, tk, cal
}

// turnAt moves the clock by d and runs tn on the day of the new instant.
func turnAt(h *harness, tk *ticker, d time.Duration, tn turn) {
	h.clk.Advance(d)
	tn.day = dayOf(h.clk.Now())
	tk.runTurn(h.t.Context(), tn)
}

// covers: A1
func TestConsoleTurnSkipsRefresh(t *testing.T) {
	t.Parallel()
	// A start every minute: a recomputed schedule would have new job states at each turn below.
	h, tk, cal := turnTicker(t, minuteJob{tickerJob{id: "quotes"}})
	rec := &consoleRec{fakeRec: h.rec.(*fakeRec)}
	tk.turner = rec
	turnAt(h, tk, 0, turn{reconcile: true})
	h.pending()
	calls := cal.total()

	for range 3 {
		turnAt(h, tk, time.Minute, turn{console: true})
	}
	if got := h.pending(); len(got) != 3 || got[0] != "console" || got[1] != "console" || got[2] != "console" {
		t.Fatalf("events of the console turns = %v, want the three console turns and no job state write", got)
	}
	if n := cal.total() - calls; n != 0 {
		t.Fatalf("Calendar calls of the console turns = %d, want 0", n)
	}
}

// covers: A2
func TestRefreshOnlyOnTriggers(t *testing.T) {
	t.Parallel()
	type step struct {
		after     time.Duration
		reconcile bool
		recompute bool
	}
	for _, tc := range []struct {
		name  string
		start string // the instant of the first turn; empty is tickerStart
		steps []step
	}{
		{"not before an hour, then at an hour", "", []step{
			{after: time.Minute}, {after: 58 * time.Minute}, {after: time.Minute, recompute: true}, {after: time.Minute},
		}},
		{"a reconcile turn, which restarts the hour", "", []step{
			{after: 30 * time.Minute, reconcile: true, recompute: true}, {after: 59 * time.Minute}, {after: time.Minute, recompute: true},
		}},
		{"the day changes", "2025-11-25T14:00:00Z", []step{ // to 23:59, then past midnight
			{after: 9*time.Hour + 59*time.Minute, reconcile: true, recompute: true}, {after: 2 * time.Minute, recompute: true},
			{after: time.Minute},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			// A start every minute all day: a recomputed schedule has a new next start, so it is written.
			h, tk, _ := turnTicker(t, minuteJob{tickerJob{id: "quotes"}})
			if tc.start != "" {
				h.clk = clockwork.NewFakeClockAt(utc(tc.start))
				tk.clk = h.clk
			}
			turnAt(h, tk, 0, turn{reconcile: true})
			h.pending()
			for i, s := range tc.steps {
				turnAt(h, tk, s.after, turn{reconcile: s.reconcile})
				wrote := false
				for _, e := range h.pending() {
					wrote = wrote || e == "put"
				}
				if wrote != s.recompute {
					t.Fatalf("step %d at %v: recomputed = %v, want %v", i, h.clk.Now().UTC(), wrote, s.recompute)
				}
			}
		})
	}
	t.Run("a probe enables a job", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		rec := &probeRec{fakeRec: &fakeRec{ev: h.ev}}
		jobs := []contracts.Job{tickerJob{id: "a", offset: 20 * time.Hour}}
		tk := New(h.fence, h.led, h.ops, tickerCal(), h.clk, rec, nil, jobs, map[string]string{"a": "no key"}, h.exe).(*ticker)
		tk.refresh(t.Context())
		turnAt(h, tk, time.Minute, turn{reconcile: true})
		if st := h.led.last()[0]; st.DisabledReason != "" || !st.NextStart.Equal(utc("2025-11-26T20:00:00Z")) {
			t.Fatalf("state after a passing probe = %+v", st)
		}
	})
}

// covers: A3
func TestJobStatesWrittenOnlyOnChange(t *testing.T) {
	t.Parallel()
	writes := func(h *harness) int {
		n := 0
		for _, e := range h.pending() {
			if e == "put" {
				n++
			}
		}
		return n
	}
	t.Run("the same states are written once", func(t *testing.T) {
		t.Parallel()
		h, tk, _ := turnTicker(t, tickerJob{id: "eod", offset: 20 * time.Hour})
		turnAt(h, tk, 0, turn{reconcile: true})
		if n := writes(h); n != 1 {
			t.Fatalf("writes of the first turn = %d, want 1", n)
		}
		turnAt(h, tk, 15*time.Minute, turn{reconcile: true})
		if n := writes(h); n != 0 {
			t.Fatalf("writes of unchanged states = %d, want 0", n)
		}
		turnAt(h, tk, 6*time.Hour, turn{reconcile: true}) // past the start: the next one is on 11-28
		if n := writes(h); n != 1 {
			t.Fatalf("writes of changed states = %d, want 1", n)
		}
		if st := h.led.last()[0]; !st.NextStart.Equal(utc("2025-11-28T20:00:00Z")) {
			t.Fatalf("state = %+v", st)
		}
	})
	t.Run("the first refresh writes even no rows", func(t *testing.T) {
		t.Parallel()
		h, tk, _ := turnTicker(t)
		turnAt(h, tk, 0, turn{reconcile: true})
		turnAt(h, tk, 15*time.Minute, turn{reconcile: true})
		if n := writes(h); n != 1 {
			t.Fatalf("writes = %d, want 1", n)
		}
	})
}

// covers: A4
func TestIdleHourCalendarReadsBounded(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cal := &countingCal{fakeCal: tickerCal(), calls: map[string]int{}}
	h.jobs = []contracts.Job{tickerJob{id: "eod", offset: 20 * time.Hour}} // no start in the hour
	h.s = New(h.fence, h.led, h.ops, cal, h.clk, h.rec, nil, h.jobs, nil, h.exe)
	go func() { _ = h.s.Run(t.Context()) }()
	h.until("put")
	h.settle()
	round := cal.total()
	if round == 0 {
		t.Fatal("no Session call for the first schedule")
	}

	for range 120 { // one hour of ceiling wakes and ticks
		h.step(30 * time.Second)
		h.settle()
	}
	if n := h.rec.(*fakeRec).count(); n != 5 {
		t.Fatalf("Reconcile calls = %d, want the start turn and four ticks", n)
	}
	if n := cal.total() - round; n > round {
		t.Fatalf("Session calls in the idle hour = %d, want at most one round of %d", n, round)
	}
}

// flakyCal fails every Session call while down is set.
type flakyCal struct {
	fakeCal
	down bool
}

func (c *flakyCal) Session(ctx context.Context, id string, day contracts.Day) (clock.Session, error) {
	if c.down {
		return clock.Session{}, errors.New("down")
	}
	return c.fakeCal.Session(ctx, id, day)
}

// A failed calendar read is neither kept nor left until the next trigger.
func TestFailedScheduleIsRetriedOnTheNextTurn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	cal := &flakyCal{fakeCal: tickerCal(), down: true}
	jobs := []contracts.Job{tickerJob{id: "eod", offset: 20 * time.Hour}}
	tk := New(h.fence, h.led, h.ops, cal, h.clk, h.rec, nil, jobs, nil, h.exe).(*ticker)
	turnAt(h, tk, 0, turn{reconcile: true})
	cal.down = false
	turnAt(h, tk, 30*time.Second, turn{console: true})
	if at, ok := tk.nextSlot(h.clk.Now()); !ok || !at.Equal(utc("2025-11-26T20:00:00Z")) {
		t.Fatalf("next start = %v %v", at, ok)
	}
}

// A slot between two ticks, after console turns that no longer recompute, still reconciles at its start.
func TestSlotStillFiresWithoutConsoleRefresh(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	rec := &consoleRec{fakeRec: h.rec.(*fakeRec)}
	h.rec = rec
	h.jobs = []contracts.Job{tickerJob{id: "a", offset: 14*time.Hour + 17*time.Minute}}
	h.run()
	h.until("reconcile:2025-11-26") // the start turn
	start := utc("2025-11-26T14:17:00Z")
	var at []time.Time
	for h.clk.Now().Before(start) {
		h.step(30 * time.Second)
		h.settle()
		if slices.Contains(h.pending(), "reconcile:2025-11-26") {
			at = append(at, h.clk.Now().UTC())
		}
	}
	want := []time.Time{utc("2025-11-26T14:10:00Z"), start} // the first tick, then the slot
	if !slices.EqualFunc(at, want, time.Time.Equal) {
		t.Fatalf("Reconcile at %v, want %v", at, want)
	}
}
