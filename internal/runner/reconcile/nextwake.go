package reconcile

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
)

// wakeRetry is how long after a check a key that may run again is asked again.
const wakeRetry = 15 * time.Minute

// Why the next check is needed.
const (
	wakeDue         = "due"
	wakeForRetry    = "retry"
	wakeWindowClose = "window_close"
)

// wakeCalc gathers over one walk the earliest instant at which another Reconcile can change something.
type wakeCalc struct {
	start  time.Time // when the walk began
	at     time.Time // zero while nothing is pending
	reason string
	// waits is each thing waited for, stuck the jobs with a missing key for which nothing is.
	waits []waitEntry
	stuck map[string]bool
	// feeds is feedsOf the plan of the day checked whole.
	feeds map[string]map[string]bool
	// planFailed is set when a Plan failed in the check: the keys of that job are not known, so the day is not settled.
	planFailed bool
}

func (w *wakeCalc) add(e waitEntry) {
	w.waits = append(w.waits, e)
}

func (w *wakeCalc) stick(job string) {
	if w.stuck == nil {
		w.stuck = map[string]bool{}
	}
	w.stuck[job] = true
}

// wakeBox holds the answer of the last Reconcile. It is a pointer of the reconciler, so its copies share it.
type wakeBox struct {
	mu    sync.Mutex
	calc  wakeCalc
	known bool
}

func (b *wakeBox) set(calc wakeCalc, known bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calc, b.known = calc, known
}

// NextWake says when the next Reconcile is needed after the last one, and why: the earliest of the retry of a
// key that may run again, the due time of a key not yet due (unless a repeated job starts then) and the window close of a missing key. A zero at
// means that nothing is pending. ok is false when the last pass was no successful Reconcile.
func (r *reconciler) NextWake() (at time.Time, reason string, ok bool) {
	r.wake.mu.Lock()
	defer r.wake.mu.Unlock()
	return r.wake.calc.at, r.wake.calc.reason, r.wake.known
}

// noteWake adds to w what the missing keys of the day wait for, after the runs of the walk on it.
func (r *reconciler) noteWake(ctx context.Context, w *wakeCalc, day contracts.Day, p plan, sess daySessions, closes map[string]time.Time) error {
	// The keys judged here are not of ledger jobs, and neither are the marks read for them needed without one.
	present, err := r.marksIfAny(ctx, day, p)
	if err != nil {
		return err
	}
	runs, err := r.ledger.Runs(ctx, day)
	if err != nil {
		return err
	}
	byKey := runsByKey(runs)
	now := r.clk.Now()
	// The gate is asked once per job, as reconcileKeys does: it reads the ledger.
	leaves := map[string]bool{}
	for _, k := range p.keys {
		if !waitedFor(p, present, k) {
			continue
		}
		job := p.job[k]
		entry := func(at time.Time, reason string) { w.add(waitEntry{job: job.ID(), key: k, at: at, reason: reason}) }
		before := len(w.waits)
		if p.held[k] {
			if at := r.dueAtOf(job, day, k, sess); !at.After(w.start) {
				entry(now.Add(wakeRetry), wakeForRetry)
			} else if !r.repeatsAt(job, at, sess) {
				entry(at, wakeDue)
			}
		} else {
			dueAt := keyDueOf(job, day, k)
			closeAt := effectiveClose(closes[k.DatasetID], dueAt)
			if closeAt.After(now) {
				entry(closeAt, wakeWindowClose)
			}
			held, err := r.closedHeld(ctx, day, k, byKey[k], closeAt)
			if err != nil {
				return err
			}
			at, starts, ok := r.retryAt(byKey[k], closeAt, dueAt, held)
			// A key whose last run lacked its input data is left to that data, unless the check has to close it.
			left := r.leftToData(p, present, day, job, k, starts || !ok)
			if ok && starts && !left {
				// The same gate that reconcileKeys asks before it starts a key: a key left to its upstream is woken by
				// the upstream's own wake-up, and started by its end.
				leave, asked := leaves[job.ID()]
				if !asked {
					var err error
					if _, leave, err = r.gate(ctx, newDayCtx(day, p, sess, false), job, nil); err != nil {
						return err
					}
					leaves[job.ID()] = leave
				}
				left = leave
			}
			switch {
			case left:
				w.add(waitEntry{job: job.ID(), key: k, on: waitsOn(p, job, k), keys: inputsOf(p, job, k)})
			case ok:
				entry(at, wakeForRetry)
			}
		}
		if len(w.waits) == before {
			w.stick(job.ID())
		}
	}
	return nil
}

// newKey is a missing key that a check found and has not run, with its job; job is "" when there is none.
type newKey struct {
	job string
	key contracts.ExpectedKey
}

// askAfterData asks for another check of the day when its runs marked a key, more than the before marks: a job
// may plan keys only once another one has run, and one check plans a job of a day once only.
func (r *reconciler) askAfterData(ctx context.Context, day contracts.Day, before int) error {
	present, err := r.presentOn(ctx, day)
	if err == nil && len(present) > before {
		r.board.replan(day)
	}
	return err
}

// planFailedOpen reports whether a job whose Plan failed can still make its window of the day: its keys are not
// known, so the day is not done and is planned again. After the close the job is left out, so that a Plan that
// always fails holds no day and is not retried for ever.
func (r *reconciler) planFailedOpen(p plan, sess daySessions) bool {
	now := r.clk.Now()
	return slices.ContainsFunc(p.failed, func(job contracts.Job) bool {
		w, ok := windowFor(ruleOf(job, r.rule), "", sess[r.jobCalendar(job)])
		if !ok {
			return false
		}
		closeAt := w.CloseAt
		if slot, ok, err := slotAt(job, sess, r.rule); err == nil && ok {
			closeAt = effectiveClose(closeAt, slot)
		}
		return now.Before(closeAt)
	})
}

// dueAtOf is the instant a held key falls due: the later of the slot of its job and its own due time.
func (r *reconciler) dueAtOf(job contracts.Job, day contracts.Day, k contracts.ExpectedKey, sess daySessions) time.Time {
	due := keyDueOf(job, day, k)
	if slot, ok, err := slotAt(job, sess, r.rule); err == nil && ok && slot.After(due) {
		return slot
	}
	return due
}

// repeatsAt reports whether the scheduler starts the repeated job at the instant: its slot of the day, or a
// whole number of Every after it within Span. That start checks the keys due then, so no wake-up is asked for them.
func (r *reconciler) repeatsAt(job contracts.Job, at time.Time, sess daySessions) bool {
	rules := runner.RulesOf(job)
	if rules.Every <= 0 {
		return false
	}
	first, ok, err := slotAt(job, sess, r.rule)
	if err != nil || !ok {
		return false
	}
	d := at.Sub(first)
	return d >= 0 && d <= rules.Span && d%rules.Every == 0
}

// retryAt is when a later Reconcile can do something for a missing key with these runs, ok false when none
// can before its window closes, or ever once it has closed. starts is set when that something is a new run,
// which the gate of the job's upstreams still has to allow.
func (r *reconciler) retryAt(runs []store.Run, closeAt, dueAt time.Time, held bool) (at time.Time, starts, ok bool) {
	now := r.clk.Now()
	soon := now.Add(wakeRetry)
	running := slices.ContainsFunc(runs, func(run store.Run) bool { return run.Status == store.RunRunning })
	if running {
		return soon, false, true
	}
	closed := !closeAt.IsZero() && !now.Before(closeAt)
	if closed && len(runs) > 0 && !held {
		if _, _, ok := closeRow(runs, closeAt, dueAt); ok {
			return soon, false, true // the next pass closes it
		}
	}
	if _, start, _ := r.nextAttemptDue(runs, closeAt, dueAt); start {
		return soon, true, true
	}
	// Held back after an empty answer: asked again when the gap has passed.
	last := lastFinishOf(runs, reasonEmptyRun)
	if !closed {
		if t := lastEmptyFinish(runs); t.After(last) {
			last = t
		}
	}
	if until := last.Add(emptyRetryGap); !last.IsZero() && until.After(now) {
		if until.Before(soon) {
			return soon, false, true
		}
		return until, false, true
	}
	return time.Time{}, false, false
}

// closedHeld reports whether k is closed in the ledger while the store still holds it open (a missing key with a
// mark): there is nothing left to close, and only new data moves it on.
func (r *reconciler) closedHeld(
	ctx context.Context, day contracts.Day, k contracts.ExpectedKey, runs []store.Run, closeAt time.Time,
) (bool, error) {
	if len(runs) == 0 || closeAt.IsZero() || r.clk.Now().Before(closeAt) {
		return false, nil
	}
	marks, err := r.ledger.Present(ctx, day)
	if err != nil {
		return false, err
	}
	_, marked := marks[k]
	return marked, nil
}

// waitsForInput reports whether an input that gates k, planned on the day, is not marked: k cannot run before it
// is, and what the input waits for wakes the check.
func waitsForInput(p plan, present map[contracts.ExpectedKey]store.PresentStatus, job contracts.Job, k contracts.ExpectedKey) bool {
	_, wait := inputsState(gatesOf(job, k), p.keys, present, func(contracts.ExpectedKey) string { return "" })
	return wait
}

// leftToData reports whether k waits for its input data and no retry time: an input that gates it is not marked, or
// its last run lacked data that can still arrive, unless the check has to close it (mayLeave false).
func (r *reconciler) leftToData(
	p plan, present map[contracts.ExpectedKey]store.PresentStatus, day contracts.Day, job contracts.Job,
	k contracts.ExpectedKey, mayLeave bool,
) bool {
	return waitsForInput(p, present, job, k) ||
		(mayLeave && r.board.isMissing(day, k) && r.canArrive(p, present, day, job, k))
}

// canArrive reports whether something can still wake k, which lacked its input data: an input it declares is planned
// and not marked, or was marked since the last look. A job that declares none for k is woken by others.
func (r *reconciler) canArrive(
	p plan, present map[contracts.ExpectedKey]store.PresentStatus, day contracts.Day, job contracts.Job, k contracts.ExpectedKey,
) bool {
	d, ok := job.(inputDeclarer)
	if !ok || len(d.Inputs(k)) == 0 {
		return true
	}
	return slices.ContainsFunc(inputsOf(p, job, k), func(in contracts.ExpectedKey) bool {
		_, marked := present[in]
		return !marked || r.board.hasArrived(day, in)
	})
}
