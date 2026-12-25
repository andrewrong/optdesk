package sched

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// targetingRec is a reconciler that asks to be woken every 15 minutes and does a targeted check when asked for one.
type targetingRec struct {
	*fakeRec
	waker
	requests []shared.Request // one per check, written by the worker alone
	at       []time.Time
	on       *shared.Waiting
}

func (r *targetingRec) Reconcile(ctx context.Context, day contracts.Day) error {
	walk := shared.WalkOf(ctx)
	r.requests, r.at = append(r.requests, walk.Request()), append(r.at, r.now().UTC())
	walk.Check(day)
	if walk.Request().Targeted {
		walk.Target()
		walk.Plan("down", "up")
	}
	if r.on != nil {
		walk.Wait(*r.on)
	}
	return r.fakeRec.Reconcile(ctx, day)
}

func targetingHarness(t *testing.T) (*harness, *targetingRec, *lockedBuf) {
	t.Helper()
	h, buf := wakeHarness(t)
	rec := &targetingRec{fakeRec: h.rec.(*fakeRec), now: h.clk.Now, retry: 15 * time.Minute}
	h.rec = rec
	return h, rec, buf
}

func TestFullCheckOncePerUTCDay(t *testing.T) {
	t.Parallel()
	// covers: A6
	h, rec, _ := targetingHarness(t)
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26")
	for range 38 { // 14:25 to 23:40
		h.check(15*time.Minute, "reconcile:2025-11-26")
	}
	h.check(15*time.Minute, "reconcile:2025-11-26") // 23:55
	h.check(15*time.Minute, "reconcile:2025-11-27") // 00:10
	h.check(15*time.Minute, "reconcile:2025-11-27")
	h.check(15*time.Minute, "reconcile:2025-11-27")
	var full []time.Time
	for i, q := range rec.requests {
		if !q.Targeted {
			full = append(full, rec.at[i])
		}
	}
	// The start turn, then the first check of the next UTC day; the start + 10 minutes check is the start's too.
	want := []time.Time{utc("2025-11-26T14:00:00Z"), utc("2025-11-26T14:10:00Z"), utc("2025-11-27T00:10:00Z")}
	if !slices.EqualFunc(full, want, time.Time.Equal) {
		t.Fatalf("full checks at %v, want %v", full, want)
	}
}

func TestCheckLogNamesWaitingKey(t *testing.T) {
	t.Parallel()
	// covers: A7
	h, rec, buf := targetingHarness(t)
	rec.on = &shared.Waiting{Job: "chain", Day: "2025-11-25", Dataset: "quotes", Key: "AAPL", Reason: "retry"}
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26")
	h.logged(buf, "check done", "reason=start", "waiting.job=chain", "waiting.day=2025-11-25", "waiting.dataset=quotes",
		"waiting.key=AAPL", "waiting.reason=retry")
	h.check(15*time.Minute, "reconcile:2025-11-26")
	h.logged(buf, "reason=pending", "days_checked=1", "jobs=down,up", "waiting.job=chain")
}

func TestSlotOfAJobThatDoesNotRepeatAsksForToday(t *testing.T) {
	t.Parallel()
	h, rec, _ := targetingHarness(t)
	h.jobs = []contracts.Job{tickerJob{id: "a", offset: 14*time.Hour + 12*time.Minute}}
	h.run()
	h.until("reconcile:2025-11-26")
	h.check(10*time.Minute, "reconcile:2025-11-26")
	h.check(2*time.Minute, "reconcile:2025-11-26")
	if q := rec.requests[len(rec.requests)-1]; !q.Targeted || !q.Today {
		t.Fatalf("request at the job start = %+v, want targeted with today", q)
	}
}
