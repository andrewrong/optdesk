package reconcile

import (
	"context"
	"log/slog"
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
	present, byKey, err := r.dayState(ctx, day)
	if err != nil {
		return err
	}
	now := r.clk.Now()
	// The gate is asked once per job, as reconcileKeys does: it reads the ledger.
	leaves := map[string]bool{}
	for _, k := range p.keys {
		if _, ok := present[k]; ok {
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
			at, starts, ok := r.retryAt(byKey[k], closeAt, dueAt)
			left := waitsForInput(p, present, job, k)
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
				w.add(waitEntry{job: job.ID(), key: k, on: waitsOn(p, job, k)})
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

// newKeys finds a key that the day has a missing key that p, made before the runs, does not have: a job may plan
// keys only once another one has run, so another check has to start them. failed reports that a Plan failed here.
func (r *reconciler) newKeys(ctx context.Context, day contracts.Day, p plan, sess daySessions) (more newKey, failed bool, err error) {
	// A Plan that fails has been logged by the plan of this pass, or is by that of the next.
	after, err := r.planLogged(ctx, day, sess, slog.New(slog.DiscardHandler))
	if err != nil {
		return newKey{}, false, err
	}
	present, err := r.presentOn(ctx, day)
	if err != nil {
		return newKey{}, false, err
	}
	for _, k := range after.keys {
		_, planned := p.job[k]
		if _, marked := present[k]; !planned && !marked {
			return newKey{job: after.job[k].ID(), key: k}, len(after.failed) > 0, nil
		}
	}
	return newKey{}, len(after.failed) > 0, nil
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
func (r *reconciler) retryAt(runs []store.Run, closeAt, dueAt time.Time) (at time.Time, starts, ok bool) {
	now := r.clk.Now()
	soon := now.Add(wakeRetry)
	running := slices.ContainsFunc(runs, func(run store.Run) bool { return run.Status == store.RunRunning })
	if running {
		return soon, false, true
	}
	closed := !closeAt.IsZero() && !now.Before(closeAt)
	if closed && len(runs) > 0 {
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

// waitsForInput reports whether an input key of k, planned on the day, is not marked: k cannot run before it
// is, and what the input waits for wakes the check.
func waitsForInput(p plan, present map[contracts.ExpectedKey]store.PresentStatus, job contracts.Job, k contracts.ExpectedKey) bool {
	d, ok := job.(inputDeclarer)
	if !ok {
		return false
	}
	_, wait := inputsState(d.Inputs(k), p.keys, present, func(contracts.ExpectedKey) string { return "" })
	return wait
}
