package sched

import (
	"log/slog"
	"time"

	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

const (
	retryEvery  = 15 * time.Minute // a check that left something to retry, or could not tell, is repeated after this
	safetyEvery = 24 * time.Hour   // the longest time without a check
)

// Why a check ran, in its log line. A wakeAdviser answers reasonRetry, "due" or "window_close".
const (
	reasonStart = "start"
	reasonDue   = "due"
	reasonRetry = "retry"
	reasonDaily = "daily"
	reasonInput = "input"
)

// inputWaker is the optional method of the runner.Reconciler: Woken is true while an input that a key waits for has
// arrived and no check has seen it. It reads memory only, so the loop may ask.
type inputWaker interface {
	Woken() bool
}

func (t *ticker) woken() bool {
	w, ok := t.rec.(inputWaker)
	return ok && w.Woken()
}

// wakeAdviser is the optional method of the runner.Reconciler: after a Reconcile it says when the next check
// is needed and why. A zero at means that nothing is pending; ok false means that it cannot tell.
type wakeAdviser interface {
	NextWake() (at time.Time, reason string, ok bool)
}

// wakeUp is the next check the last one asked for; req is what it is to look at, a full check when zero.
type wakeUp struct {
	at     time.Time
	reason string
	req    shared.Request
}

// nextWakeUp is the wake-up after a check of req that began at started and failed or not: retryEvery from now when
// it failed, a detached run is going on or the reconciler cannot tell, and never later than safetyEvery from now.
// A failed check is asked for again as it was; what the reconciler asks for is checked targeted.
func (t *ticker) nextWakeUp(started time.Time, failed bool, req shared.Request) wakeUp {
	now := t.clk.Now()
	daily := wakeUp{at: now.Add(safetyEvery), reason: reasonDaily}
	retry := wakeUp{at: now.Add(retryEvery), reason: reasonRetry}
	a, ok := t.rec.(wakeAdviser)
	_, detached := t.rec.(runner.DetachedReconciler)
	if failed {
		retry.req = req
		return retry
	}
	if !ok || (detached && t.group.running.Load() > 0) {
		return retry
	}
	at, reason, ok := a.NextWake()
	switch {
	case !ok:
		return retry
	case at.IsZero() || at.After(daily.at):
		return daily
	case !at.After(started): // an instant the check has seen already would make it run again at once
		return retry
	}
	return wakeUp{at: at, reason: reason, req: shared.Request{Targeted: true}}
}

// finishCheck publishes the next wake-up to the loop and writes the one line of the check: why it ran and when
// the ticker wakes for the next one, for that wake-up or a job start, whichever is first. The line counts the days
// the check looked at and those it skipped as settled. A full check that succeeds is the one of its UTC date.
func (t *ticker) finishCheck(reason string, started time.Time, failed bool, walk *shared.Walk) {
	wokenBy := reason
	days, jobs := walk.Planned()
	switch {
	case !walk.Targeted() && !failed:
		t.fullOn = dayOf(started)
	case walk.Targeted() && !walk.Request().Today:
		reason = reasonPending
	}
	up := t.nextWakeUp(started, failed, walk.Request())
	t.wakeAt.Store(&up)
	next := up.at
	if at, ok := t.nextSlot(t.clk.Now()); ok && at.Before(next) {
		next = at
	}
	attrs := []any{slog.String("reason", reason), slog.String("woken_by", wokenBy), slog.Time("next", next.UTC()),
		slog.Duration("duration", t.clk.Now().Sub(started)), slog.Int("planned_days", days), slog.Int("planned_jobs", jobs)}
	t.log.Info("check done", append(attrs, checkAttrs(walk)...)...)
	select {
	case t.wake <- struct{}{}:
	default:
	}
}
