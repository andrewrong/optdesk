package sched

import (
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// waker answers NextWake: nothing pending, or retry that long after the call when retry is positive.
type waker struct {
	now   func() time.Time
	retry time.Duration
}

func (w waker) NextWake() (time.Time, string, bool) {
	if w.retry > 0 {
		return w.now().Add(w.retry), "retry", true
	}
	return time.Time{}, "", true
}

type wakeRec struct {
	*fakeRec
	waker
}

type wakeDetachedRec struct {
	*detachedRec
	waker
}

// quiet advances the clock by d and fails when a check ran.
func (h *harness) quiet(d time.Duration) {
	h.t.Helper()
	h.step(d)
	h.settle()
	got := h.pending()
	if slices.ContainsFunc(got, func(e string) bool { return strings.HasPrefix(e, "reconcile:") || strings.HasPrefix(e, "start:") }) {
		h.t.Fatalf("a check ran at %s: %v", h.clk.Now().UTC().Format(time.TimeOnly), got)
	}
}

// check advances the clock by d and waits for the check that emits want.
func (h *harness) check(d time.Duration, want string) {
	h.t.Helper()
	h.step(d)
	h.until(want)
	h.settle()
}

func (h *harness) logged(buf *lockedBuf, parts ...string) {
	h.t.Helper()
	for line := range strings.Lines(buf.String()) {
		if !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(line, p) }) {
			return
		}
	}
	h.t.Fatalf("no log line with %v in %q", parts, buf.String())
}

func wakeHarness(t *testing.T) (*harness, *lockedBuf) {
	t.Helper()
	h := newHarness(t)
	buf := &lockedBuf{}
	h.log = slog.New(slog.NewTextHandler(buf, nil))
	return h, buf
}

func TestTickerSleepsWhenNothingPending(t *testing.T) {
	t.Parallel()
	// covers: A1
	h, buf := wakeHarness(t)
	h.rec = wakeRec{fakeRec: h.rec.(*fakeRec), now: h.clk.Now}
	h.jobs = []contracts.Job{tickerJob{id: "a", offset: 16 * time.Hour}}
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26") // the check 10 minutes after the start stays
	for range 7 {                                   // up to 15:55
		h.quiet(15 * time.Minute)
	}
	h.check(5*time.Minute, "reconcile:2025-11-26") // the job start
	h.logged(buf, "reason=start", "next=2025-11-26T16:00:00")
	h.logged(buf, "reason=due", "next=")
}

func TestTickerWakesForRetry(t *testing.T) {
	t.Parallel()
	// covers: A2
	h, buf := wakeHarness(t)
	h.rec = wakeRec{fakeRec: h.rec.(*fakeRec), now: h.clk.Now, retry: 15 * time.Minute}
	h.jobs = []contracts.Job{tickerJob{id: "a", offset: 14*time.Hour + 12*time.Minute}}
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26")
	h.check(2*time.Minute, "reconcile:2025-11-26") // the job start, 14:12
	h.quiet(13 * time.Minute)                      // 14:25
	h.check(2*time.Minute, "reconcile:2025-11-26") // 15 minutes after the last check
	h.logged(buf, "reason=retry", "next=2025-11-26T14:42:00")
}

func TestTickerRechecksAfterErrorOrBusy(t *testing.T) {
	t.Parallel()
	// covers: A5
	for _, tc := range []struct {
		name   string
		busy   bool
		events []string // one per check
	}{
		{"error", false, []string{"reconcile:2025-11-26", "reconcile:2025-11-26", "reconcile:2025-11-26", "reconcile:2025-11-26"}},
		{"busy", true, []string{"start:A", "start:B", "start:C", "start:D"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, _ := wakeHarness(t)
			base := h.rec.(*fakeRec)
			passes := func() int { return 3 } // the busy case counts its launches, which emit on their own goroutines
			if tc.busy {
				rec := newDetachedRec(base, []string{"A"}, []string{"B"}, []string{"C"}, []string{"D"})
				h.rec = wakeDetachedRec{detachedRec: rec, now: h.clk.Now}
				t.Cleanup(func() { close(rec.release) })
				passes = func() int {
					rec.mu.Lock()
					defer rec.mu.Unlock()
					return rec.pass
				}
			} else {
				base.err = errors.New("down")
				h.rec = wakeRec{fakeRec: base, now: h.clk.Now}
			}
			h.jobs = []contracts.Job{tickerJob{id: "a", offset: 14*time.Hour + 12*time.Minute}}
			h.run()
			h.until(tc.events[0])
			h.check(10*time.Minute, tc.events[1])
			h.check(2*time.Minute, tc.events[2]) // the job start, 14:12
			h.quiet(13 * time.Minute)            // 14:25
			if tc.busy {                         // the three runs hold a timer each: wait for the loop's own, then for its turn
				if err := h.clk.BlockUntilContext(t.Context(), 4); err != nil {
					t.Fatal(err)
				}
				h.settle()
			}
			if n := passes(); n != 3 {
				t.Fatalf("checks by 14:25 = %d, want 3", n)
			}
			h.check(2*time.Minute, tc.events[3]) // 14:27
		})
	}
}

func TestTickerDailySafetyPass(t *testing.T) {
	t.Parallel()
	// covers: A6
	h, buf := wakeHarness(t)
	h.rec = wakeRec{fakeRec: h.rec.(*fakeRec), now: h.clk.Now}
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26") // 14:10
	for range 23 {
		h.quiet(time.Hour)
	}
	h.check(time.Hour, "reconcile:2025-11-27") // 14:10 the next day
	h.logged(buf, "reason=daily", "next=2025-11-28T14:10:00")
}
