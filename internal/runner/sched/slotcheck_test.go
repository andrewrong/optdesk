package sched

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// slotRec adds CheckSlot to a waker reconciler: each call emits "slot:<day>:<ids>".
type slotRec struct{ wakeRec }

func (r slotRec) CheckSlot(_ context.Context, day contracts.Day, ids []string, _ runner.Spawn) error {
	r.ev.emit("slot:" + string(day) + ":" + strings.Join(ids, ","))
	return nil
}

// everyJob is a tickerJob that starts every minute for ten minutes from its offset.
type everyJob struct{ tickerJob }

func (j everyJob) Rules() runner.JobRules {
	r := j.tickerJob.Rules()
	r.Every, r.Span = time.Minute, 10*time.Minute
	return r
}

// slotHarness has a reconciler that asks to be checked again retry after each check (never when zero), with a job
// "spot" repeating from 14:12.
func slotHarness(t *testing.T, retry time.Duration, jobs ...contracts.Job) (*harness, *lockedBuf) {
	t.Helper()
	h, buf := wakeHarness(t)
	h.rec = slotRec{wakeRec{fakeRec: h.rec.(*fakeRec), now: h.clk.Now, retry: retry}}
	h.jobs = append([]contracts.Job{everyJob{tickerJob{id: "spot", offset: 14*time.Hour + 12*time.Minute}}}, jobs...)
	return h, buf
}

// started runs the ticker past the start check and the check 10 minutes after it, at 14:10.
func (h *harness) started() {
	h.t.Helper()
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26")
}

// slot advances the clock by d and waits for the slot check that emits want; a full check in its place fails.
func (h *harness) slot(d time.Duration, want string) {
	h.t.Helper()
	h.step(d)
	for e := range h.ev {
		if e == want {
			break
		}
		if strings.HasPrefix(e, "reconcile:") {
			h.t.Fatalf("a full check ran at %s, want %s", h.clk.Now().UTC().Format(time.TimeOnly), want)
		}
	}
	h.settle()
	for _, e := range h.pending() {
		if strings.HasPrefix(e, "reconcile:") {
			h.t.Fatalf("a full check ran with %s", want)
		}
	}
}

func TestTickerRepeatedSlotRunsSlotCheck(t *testing.T) {
	t.Parallel()
	// covers: A2
	h, _ := slotHarness(t, 0, tickerJob{id: "daily", offset: 16 * time.Hour})
	h.started()
	h.slot(2*time.Minute, "slot:2025-11-26:spot") // 14:12
	h.slot(time.Minute, "slot:2025-11-26:spot")   // 14:13
}

func TestTickerSlotCheckKeepsWakeUp(t *testing.T) {
	t.Parallel()
	// covers: A4
	h, _ := slotHarness(t, 15*time.Minute)
	h.started() // the check of 14:10 asks for one at 14:25
	h.slot(2*time.Minute, "slot:2025-11-26:spot")
	for range 10 { // up to 14:22, the last slot of the job
		h.slot(time.Minute, "slot:2025-11-26:spot")
	}
	h.quiet(2 * time.Minute)                     // 14:24
	h.check(time.Minute, "reconcile:2025-11-26") // 14:25
}

func TestTickerSlotCheckLogLine(t *testing.T) {
	t.Parallel()
	// covers: A8
	h, buf := slotHarness(t, 0, everyJob{tickerJob{id: "spot2", offset: 14*time.Hour + 12*time.Minute}})
	h.started()
	h.slot(2*time.Minute, "slot:2025-11-26:spot,spot2")
	h.logged(buf, "check done", "reason=slot", "jobs=spot,spot2", "days_checked=1", "next=2025-11-26T14:13:00")
}

func TestTickerMixedSlotRunsFullCheck(t *testing.T) {
	t.Parallel()
	// covers: A3
	h, _ := slotHarness(t, 0, tickerJob{id: "daily", offset: 14*time.Hour + 13*time.Minute})
	h.started()
	h.slot(2*time.Minute, "slot:2025-11-26:spot") // 14:12
	h.check(time.Minute, "reconcile:2025-11-26")  // 14:13, both jobs
}

func TestTickerWithoutSlotCheckerRunsFullCheck(t *testing.T) {
	t.Parallel()
	// covers: A7
	h, _ := slotHarness(t, 0)
	h.rec = h.rec.(slotRec).wakeRec
	h.started()
	h.check(2*time.Minute, "reconcile:2025-11-26") // 14:12
}

// The starts after the last one of a job retry nothing, so a full check follows it within the retry interval: it
// runs what the slot check left missing (an error, a held lock, a retryable run).
func TestTickerLastSlotIsFollowedByFullCheck(t *testing.T) {
	t.Parallel()
	// covers: A4
	h, _ := slotHarness(t, 0)
	h.started()
	h.slot(2*time.Minute, "slot:2025-11-26:spot")
	for range 10 { // up to 14:22, the last slot of the job
		h.slot(time.Minute, "slot:2025-11-26:spot")
	}
	h.quiet(14 * time.Minute) // 14:36
	h.step(time.Minute)       // 14:37
	h.settle()
	if got := h.pending(); !slices.Contains(got, "reconcile:2025-11-26") {
		t.Fatalf("no full check 15 minutes after the last slot: %v", got)
	}
}

// requestRec is a slotRec that records what each Reconcile is asked for.
type requestRec struct {
	slotRec
	requests *[]shared.Request // written by the worker alone
}

func (r requestRec) Reconcile(ctx context.Context, day contracts.Day) error {
	walk := shared.WalkOf(ctx)
	*r.requests = append(*r.requests, walk.Request())
	if walk.Request().Targeted {
		walk.Target()
	}
	return r.slotRec.Reconcile(ctx, day)
}

func TestTickerLastSlotJoinsAnEarlierWakeUp(t *testing.T) {
	t.Parallel()
	h, _ := slotHarness(t, 15*time.Minute)
	var requests []shared.Request
	h.rec = requestRec{slotRec: h.rec.(slotRec), requests: &requests}
	h.started() // the check of 14:10 asks for one at 14:25, before the retry of the last slot
	h.slot(2*time.Minute, "slot:2025-11-26:spot")
	for range 10 { // up to 14:22, the last slot of the job
		h.slot(time.Minute, "slot:2025-11-26:spot")
	}
	h.check(3*time.Minute, "reconcile:2025-11-26") // 14:25
	if q := requests[len(requests)-1]; !q.Targeted || !slices.Contains(q.Jobs, "spot") {
		t.Fatalf("request at the earlier wake-up = %+v, want targeted with the job of the last slot", q)
	}
}
