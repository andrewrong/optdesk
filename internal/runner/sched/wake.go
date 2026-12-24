package sched

import (
	"log/slog"
	"time"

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
)

// wakeAdviser is the optional method of the runner.Reconciler: after a Reconcile it says when the next check
// is needed and why. A zero at means that nothing is pending; ok false means that it cannot tell.
type wakeAdviser interface {
	NextWake() (at time.Time, reason string, ok bool)
}

// wakeUp is the next check the last one asked for.
type wakeUp struct {
	at     time.Time
	reason string
}

// nextWakeUp is the wake-up after a check that began at started and failed or not: retryEvery from now when
// it failed, a run is going on or the reconciler cannot tell, and never later than safetyEvery from now.
func (t *ticker) nextWakeUp(started time.Time, failed bool) wakeUp {
	now := t.clk.Now()
	daily := wakeUp{at: now.Add(safetyEvery), reason: reasonDaily}
	retry := wakeUp{at: now.Add(retryEvery), reason: reasonRetry}
	a, ok := t.rec.(wakeAdviser)
	if !ok || failed || t.group.running.Load() > 0 {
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
	return wakeUp{at: at, reason: reason}
}

// finishCheck publishes the next wake-up to the loop and writes the one line of the check: why it ran and when
// the ticker wakes for the next one, for that wake-up or a job start, whichever is first. The line counts the days
// the check looked at and those it skipped as settled.
func (t *ticker) finishCheck(reason string, started time.Time, failed bool, walk *shared.Walk) {
	up := t.nextWakeUp(started, failed)
	t.wakeAt.Store(&up)
	next := up.at
	if at, ok := t.nextSlot(t.clk.Now()); ok && at.Before(next) {
		next = at
	}
	checked, skipped := walk.Counts()
	t.log.Info("check done", slog.String("reason", reason), slog.Time("next", next.UTC()),
		slog.Int("days_checked", checked), slog.Int("days_skipped", skipped))
	select {
	case t.wake <- struct{}{}:
	default:
	}
}
