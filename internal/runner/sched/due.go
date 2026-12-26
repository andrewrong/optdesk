package sched

import (
	"context"
	"log/slog"
	"slices"
	"time"
)

// dueQuery is the optional part of the runner.Reconciler that makes the ledger the ticker's source of work
// (docs/design/scheduler.md).
type dueQuery interface {
	// ByLedger reports whether there is a ledger to run by; Run asks it once.
	ByLedger() bool
	// NextDue is when the earliest item of the ledger is due, zero when none is known. It reads memory only, so
	// the loop may ask.
	NextDue() time.Time
	// RunDue asks for the items that are due, and nothing else.
	RunDue(ctx context.Context) error
	// Audit writes the items the ledger lacks as due ones.
	Audit(ctx context.Context) error
}

// requestWaiter is the optional part of the runner.ConsoleClaimer of a ticker run by the ledger. With it an idle
// ticker does not poll the request queue.
type requestWaiter interface {
	// WaitRequest blocks until a request may have been posted, or ctx ends.
	WaitRequest(ctx context.Context) error
	// RequestWaiting reports whether the last claim left something to read again. It reads memory only, so the loop
	// may ask.
	RequestWaiting() bool
}

// listenAgain is how long after a failed wait for a request the next one starts.
const listenAgain = time.Minute

// dueEvery is the longest time between two due queries: it catches a trigger that did not arrive.
const dueEvery = time.Hour

// dueLoop is the loop of a ticker run by the ledger. Work starts for three reasons alone: the time of a job, the time
// of an item of the ledger (which an input that settled brings to now) and, at the latest, the hourly due query. No
// check runs at the start and no whole day is planned.
func (t *ticker) dueLoop(ctx context.Context, start time.Time, first string) error {
	nextExe := start.Add(tickEvery)
	mark, lastTurn, skipped := start, start, false
	var lastQuery time.Time
	audited := dayOf(start)
	nextPaused := start.Add(pausedProbeEvery)
	t.covered.Store(mark.UnixNano())
	if t.submit(turn{query: true, day: dayOf(start)}) {
		lastQuery = start
	}
	for {
		now := t.clk.Now()
		wait := min(lastTurn.Add(ceiling).Sub(now), nextExe.Sub(now), t.queryAt(lastQuery).Sub(now))
		if at, ok := t.nextSlot(mark); ok {
			wait = min(wait, at.Sub(now))
		}
		if skipped {
			wait = busyRetry
		}
		fire, stopTimer := t.timer(now, t.pausedWait(now, nextPaused, max(wait, 0), skipped))
		select {
		case <-ctx.Done():
			stopTimer()
			return nil
		case <-t.wake:
			stopTimer()
			continue
		case <-fire:
		}
		stopTimer()
		now = t.clk.Now()
		lastTurn = now
		t.lastTick.Store(now.UnixNano())
		t.ticks.Add(1)
		exeDue := !now.Before(nextExe)
		if exeDue {
			if id, err := t.exe(); err == nil && id != first {
				return ErrExecutableChanged
			}
		}
		if w, ok := t.claimer.(requestWaiter); t.claimer != nil && (!ok || w.RequestWaiting()) {
			t.signalConsole()
		}
		tn := turn{day: dayOf(now), probe: exeDue, slot: t.startedIn(mark, now),
			query: !t.queryAt(lastQuery).After(now), audit: dayOf(now) != audited, repause: t.pausedDue(now, nextPaused)}
		if skipped = !t.submit(tn); skipped {
			continue
		}
		nextPaused = nextPausedProbe(now, nextPaused, tn.repause || exeDue)
		for !nextExe.After(now) {
			nextExe = nextExe.Add(tickEvery)
		}
		if tn.query {
			lastQuery = now
		}
		audited = tn.day
		mark = now
		t.covered.Store(mark.UnixNano())
	}
}

// chooseLoop gives the loop of the ticker: the one run by the ledger when the reconciler has a ledger. That one also
// starts the wait for requests, which closes listenDone when it ends; without one it is closed already.
func (t *ticker) chooseLoop(ctx context.Context) (loop func(context.Context, time.Time, string) error,
	listenDone <-chan struct{},
) {
	done := make(chan struct{})
	q, ok := t.rec.(dueQuery)
	if !ok || !q.ByLedger() {
		close(done)
		return t.loop, done
	}
	t.due = q
	w, ok := t.claimer.(requestWaiter)
	if !ok {
		close(done)
		return t.dueLoop, done
	}
	go func() { defer close(done); t.awaitRequests(ctx, w) }()
	return t.dueLoop, done
}

// signalConsole asks the console goroutine to claim; a signal that is still pending is enough.
func (t *ticker) signalConsole() {
	select {
	case t.consoleSig <- struct{}{}:
	default:
	}
}

// awaitRequests signals the console each time a request is posted, until ctx ends.
func (t *ticker) awaitRequests(ctx context.Context, w requestWaiter) {
	for {
		err := w.WaitRequest(ctx)
		switch {
		case ctx.Err() != nil:
			return
		case err == nil:
			t.signalConsole()
			continue
		}
		t.log.Error("wait for requests failed", slog.String("kind", errorKind(err)))
		select {
		case <-ctx.Done():
			return
		case <-t.clk.After(listenAgain):
		}
	}
}

// queryAt is when the next due query is: the time of the earliest item, at most dueEvery after the last one and never
// sooner than busyRetry after it. It is in the past when no query ran yet.
func (t *ticker) queryAt(last time.Time) time.Time {
	at := last.Add(dueEvery)
	if next := t.due.NextDue(); !next.IsZero() && next.Before(at) {
		at = next
	}
	if floor := last.Add(busyRetry); at.Before(floor) {
		return floor
	}
	return at
}

// startedIn are the jobs with a start in (mark, now].
func (t *ticker) startedIn(mark, now time.Time) []string {
	p := t.starts.Load()
	if p == nil {
		return nil
	}
	var ids []string
	for _, s := range *p {
		if s.At.After(mark) && !s.At.After(now) && !slices.Contains(ids, s.JobID) {
			ids = append(ids, s.JobID)
		}
	}
	return ids
}

// runDueTurn is the worker task of a ticker run by the ledger.
func (t *ticker) runDueTurn(ctx context.Context, tn turn) {
	switch {
	case tn.probe && len(t.disabled) > 0:
		t.reprobe(ctx, &tn, t.probe)
	case tn.repause:
		t.reprobe(ctx, &tn, t.probePaused)
	}
	// A job that is back has its starts to plan, its gaps to clear and its due items to run.
	back := tn.reconcile
	if back {
		tn.query, t.refreshedAt = true, time.Time{}
	}
	// The calendar is read once a day: the starts of the next days are known from it.
	if tn.day != t.refreshedDay || t.refreshedAt.IsZero() {
		t.refresh(ctx)
		t.refreshedDay = tn.day
	}
	if len(tn.slot) > 0 {
		t.checkSlot(ctx, tn.day, tn.slot)
	}
	if back && !tn.audit && t.gaps != nil {
		sctx, cancel := context.WithTimeout(ctx, syncTimeout)
		_ = t.gaps.Sync(sctx, tn.day, t.disabledCopy())
		cancel()
	}
	if tn.audit {
		if err := t.due.Audit(ctx); err != nil {
			t.log.Error("ledger audit failed", slog.String("kind", errorKind(err)))
		}
		if t.gaps != nil {
			sctx, cancel := context.WithTimeout(ctx, syncTimeout)
			_ = t.gaps.Sync(sctx, tn.day, t.disabledCopy())
			cancel()
		}
	}
	if tn.query {
		if err := t.due.RunDue(ctx); err != nil {
			t.log.Error("due query failed", slog.String("kind", errorKind(err)))
		}
	}
	// The notices are looked for when something ran.
	if (len(tn.slot) > 0 || tn.audit) && t.gaps != nil {
		t.tickHook(ctx)
	}
}
