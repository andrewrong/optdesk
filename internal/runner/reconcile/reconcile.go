// Package reconcile is the runner step: it materialises dataset windows and
// reconciles expected keys against present keys through store.OpsLedger.
// Keys are opaque; dataset content is never read.
package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/jonboulle/clockwork"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
)

const (
	owner = "runner"
	// backfillOwnerPrefix starts the lease owner of a Backfill call.
	backfillOwnerPrefix = "backfill:"
	leaseTTL            = 10 * time.Minute

	reasonCrashed = "crashed"
	reasonLate    = "late"
	// reasonEmptyBeforeClose marks a finished run that came back empty before the window
	// close: the key stays missing and the run does not count toward the two-run cap.
	reasonEmptyBeforeClose = "empty_before_close"
	// emptyRetryGap is the least time between two asks of a key that came back empty before the
	// close: a run starts only when the newest empty_before_close run finished at least this long
	// ago. FRED and similar sources publish a day's value after the day; six hours is a trial value.
	emptyRetryGap = 6 * time.Hour
	// The reason "expired" explains a key whose last run ended retryable and whose window has closed.
	reasonExpired = "expired"
	// reasonPartial explains a closed key whose run stored usable rows but did not finish it: the key is
	// partly there, which is not the same as no data (expired).
	reasonPartial = "partial"
	// reasonCrashedRepeatedly is written at the close on the latest of three crashed or abandoned_stop runs.
	reasonCrashedRepeatedly = "crashed_repeatedly"
)

type reconciler struct {
	ledger store.OpsLedger
	cal    clock.Calendar
	clk    clock.Clock
	jobs   []contracts.Job
	rule   runner.WindowRule
	kr     runner.KeyRunner
	// sched renews the run lease on fclk while a call runs; nil (the commands) renews nothing.
	sched store.SchedulerLedger
	fclk  clockwork.Clock
	// known is the set of the calendars of the jobs, other than the rule's, that answered Session
	// when the reconciler was built; a calendar of it that later runs out is logged and loses its
	// jobs, any other calendar's error is returned.
	known map[string]bool
	// repaired is set once the repair at start has run.
	repaired *sync.Once
	log      *slog.Logger
	// locks is the per-job lock set; WithJobLocks replaces the private one.
	locks runner.JobLocks
	// wake is what NextWake answers.
	wake *wakeBox
	// settled are the past days Reconcile does not check again.
	settled *settledDays
	// memory is what the checks left open, for a targeted check.
	memory *memory
	// board is what the key runner says about the keys that wait for input data.
	board *inputBoard
}

// New builds the reconciler with the default window rule (DefaultCalendarID, no offsets).
func New(l store.OpsLedger, cal clock.Calendar, clk clock.Clock, jobs []contracts.Job) runner.Reconciler {
	return NewWithRule(l, cal, clk, jobs, runner.WindowRule{})
}

// NewWithRule builds the reconciler with an explicit window rule.
func NewWithRule(l store.OpsLedger, cal clock.Calendar, clk clock.Clock, jobs []contracts.Job, rule runner.WindowRule) runner.Reconciler {
	return newReconciler(l, nil, cal, clk, jobs, rule, nil)
}

// NewReconciler builds the reconciler and backfiller pair of the scheduler. Both renew
// ops.run_lease through sched every 30 s while they run and release it by defer when
// cancelled; kr runs every key (nil builds NewKeyRunner).
func NewReconciler(
	l store.OpsLedger, sched store.SchedulerLedger, cal clock.Calendar, clk clockwork.Clock, jobs []contracts.Job, rule runner.WindowRule, kr runner.KeyRunner,
) (runner.Reconciler, runner.Backfiller) {
	r := newReconciler(l, sched, cal, clk, jobs, rule, kr)
	return r, r
}

func newReconciler(
	l store.OpsLedger, sched store.SchedulerLedger, cal clock.Calendar, clk clock.Clock, jobs []contracts.Job, rule runner.WindowRule, kr runner.KeyRunner,
) *reconciler {
	fclk := withClockwork(clk)
	if kr == nil {
		kr = NewKeyRunner(l, sched, fclk)
	}
	r := &reconciler{ledger: l, cal: cal, clk: clk, jobs: jobs, rule: rule, kr: kr, sched: sched, fclk: fclk, log: slog.Default(),
		locks: shared.NewJobLocks(), repaired: new(sync.Once), wake: new(wakeBox), settled: new(settledDays), memory: new(memory),
		board: boardOf(kr)}
	r.known = r.probeKnown()
	return r
}

// WithJobLocks sets the per-job lock set of a reconciler or backfiller built by this package;
// reconcilers given one set share it. Without it a reconciler has a private set. Any other
// value is left unchanged.
func WithJobLocks(r any, locks runner.JobLocks) {
	if rec, ok := r.(*reconciler); ok && locks != nil {
		rec.locks = locks
	}
}

// Reconcile handles every session day after the cursor up to day, in order. A day that is
// not fully reconciled does not stop the walk: the cursor holds on it, and the days after
// it are still reconciled. The cursor is set to a day only when that day and every day
// before it are done, so every day at or before the cursor is complete.
func (r *reconciler) Reconcile(ctx context.Context, day contracts.Day) (err error) {
	ctx, release, err := r.holdLease(ctx, owner)
	if err != nil {
		return err
	}
	defer release(&err)

	r.wake.set(wakeCalc{}, false)
	ctx = r.ledgerCheck(withPlanCache(ctx))
	if req := shared.WalkOf(ctx).Request(); req.Targeted && r.memory.ready {
		return r.pendingCheck(ctx, day, req)
	}
	r.memory.ready = false
	r.board.take() // every day is checked: what arrived before is seen
	start := r.clk.Now()
	cur, err := r.ledger.Cursor(ctx)
	if err != nil {
		return err
	}
	if err := r.repairOnce(ctx, cur, day); err != nil {
		return err
	}
	if cur, err = r.ledger.Cursor(ctx); err != nil {
		return err
	}
	days, sessionsByDay, err := r.walk(ctx, cur.Day, day)
	if err != nil {
		return err
	}
	r.settled.daily(start)
	r.memory.days = map[contracts.Day]*dayMemo{}
	prefix := true // every day walked so far is done
	for _, d := range days {
		done, err := r.checkDay(ctx, d, day, sessionsByDay[d], start)
		if err != nil {
			return err
		}
		if !done {
			prefix = false
		}
		if !prefix {
			continue
		}
		if err := r.ledger.SetCursor(ctx, store.Cursor{Day: d}); err != nil {
			return err
		}
	}
	r.memory.ready = true
	return r.followArrivals(ctx, day, days, sessionsByDay, start)
}

// checkDay is checkWhole for a day of the walk up to today: a settled day answers as its last check did.
func (r *reconciler) checkDay(ctx context.Context, day, today contracts.Day, sess daySessions, start time.Time) (bool, error) {
	done, ok, token := r.settled.get(day)
	if ok && day < today {
		shared.WalkOf(ctx).Skip(day)
		r.memory.days[day] = &dayMemo{done: done, token: token}
		return done, nil
	}
	shared.WalkOf(ctx).Check(day)
	r.board.planned(day)
	m, err := r.checkWhole(ctx, day, today, sess, start)
	if err != nil {
		return false, err
	}
	r.memory.days[day] = m
	return m.done, nil
}

// plan is the merged plan of all jobs for a day.
type plan struct {
	keys []contracts.ExpectedKey
	job  map[contracts.ExpectedKey]contracts.Job
	hash string
	// held is the set of expected keys whose job is Scheduled and not yet due: the clock is before
	// the job's slot instant on the day. It is set only when plan has the sessions of the day.
	held map[contracts.ExpectedKey]bool
	// failed are the jobs skipped because their Plan returned an error.
	failed []contracts.Job
}

// plan merges the plans of the jobs for day. With sess, a job is planned only when its own calendar
// has a session in it; with nil sess every job is planned. A held job is planned like any other, so
// its keys, job and hash are in the plan; only held records that it is not yet due.
func (r *reconciler) plan(ctx context.Context, day contracts.Day, sess daySessions) (plan, error) {
	return r.planLogged(ctx, day, sess, r.log)
}

// planLogged is plan with the logger for the jobs it skips. A job whose Plan returns an error is
// skipped for this pass: its keys, job and hash entry are left out and the other jobs are planned.
// The log line has the job id, the day and the kind of the error, never its text, which may hold a
// secret.
func (r *reconciler) planLogged(ctx context.Context, day contracts.Day, sess daySessions, lg *slog.Logger) (plan, error) {
	p := plan{job: map[contracts.ExpectedKey]contracts.Job{}, held: map[contracts.ExpectedKey]bool{}}
	h := sha256.New()
	for _, j := range r.jobs {
		if _, ok := sess[r.jobCalendar(j)]; sess != nil && !ok {
			continue
		}
		keys, hash, err := planOf(ctx, j, day)
		if err != nil {
			kind := "error"
			if te, ok := errors.AsType[contracts.TypedError](err); ok {
				kind = string(te.Kind())
			}
			lg.Warn("plan failed, job skipped", slog.String("job", j.ID()), slog.String("day", string(day)), slog.String("kind", kind))
			p.failed = append(p.failed, j)
			continue
		}
		fmt.Fprintf(h, "%s=%s;", j.ID(), hash)
		notYet, err := r.notDue(j, sess)
		if err != nil {
			return plan{}, err
		}
		for _, k := range keys {
			if _, dup := p.job[k]; !dup {
				p.job[k] = j
				p.keys = append(p.keys, k)
				if notYet || r.keyNotDue(j, day, k, sess) {
					p.held[k] = true
				}
			}
		}
	}
	sort.Slice(p.keys, func(a, b int) bool {
		if p.keys[a].DatasetID != p.keys[b].DatasetID {
			return p.keys[a].DatasetID < p.keys[b].DatasetID
		}
		return p.keys[a].SubjectKey < p.keys[b].SubjectKey
	})
	p.hash = hex.EncodeToString(h.Sum(nil))
	return p, nil
}

// notDue reports whether job is Scheduled and the clock is before its slot instant on the day of
// sess. A job that is not Scheduled, a nil sess, or a job whose calendar has no session is never held.
func (r *reconciler) notDue(job contracts.Job, sess daySessions) (bool, error) {
	at, ok, err := slotAt(job, sess, r.rule)
	if err != nil || !ok {
		return false, err
	}
	return r.clk.Now().Before(at), nil
}

// keyNotDue reports whether job is a KeyDue job and the clock is before the instant of key on day. A nil
// sess, as for notDue, holds nothing.
func (r *reconciler) keyNotDue(job contracts.Job, day contracts.Day, key contracts.ExpectedKey, sess daySessions) bool {
	kd, ok := job.(runner.KeyDue)
	if !ok || sess == nil {
		return false
	}
	at, ok := kd.KeyDueAt(string(day), key.SubjectKey)
	return ok && r.clk.Now().Before(at)
}

// slotAt is the slot instant of a Scheduled job on the day of sess, taken from its declared schedule
// (def is the window rule that names the calendar of a schedule that names none). ok is false for a job
// that is not Scheduled, a nil sess, or a job whose calendar has no session that day.
func slotAt(job contracts.Job, sess daySessions, def runner.WindowRule) (at time.Time, ok bool, err error) {
	rules := runner.RulesOf(job)
	if !rules.Scheduled || sess == nil {
		return time.Time{}, false, nil
	}
	cal, anchor, zone, offset := rules.Calendar, rules.Anchor, rules.Zone, rules.Offset
	if cal == "" {
		cal = calendarIDOf(ruleOf(job, def))
	}
	s, has := sess[cal]
	if !has {
		return time.Time{}, false, nil
	}
	at, err = shared.At(runner.Slot{JobID: job.ID(), CalendarID: cal, Anchor: anchor, Zone: zone, Offset: offset}, s)
	if err != nil {
		return time.Time{}, false, err
	}
	return at, true, nil
}

// reconcileDay plans the day, puts its windows, starts the repair and crash re-runs
// and reports whether every expected key is present or no_value.
func (r *reconciler) reconcileDay(ctx context.Context, s clock.Session) (bool, error) {
	return r.reconcileOn(ctx, s.Day, daySessions{calendarIDOf(r.rule): s}, &wakeCalc{})
}

// reconcileOn is reconcileDay for a day that may be a session of several calendars: sess holds the
// session of each calendar that has one. What the keys left missing wait for goes into wake.
func (r *reconciler) reconcileOn(ctx context.Context, day contracts.Day, sess daySessions, wake *wakeCalc) (bool, error) {
	p, err := r.plan(ctx, day, sess)
	if err != nil {
		return false, err
	}
	wake.planFailed = len(p.failed) > 0
	wake.feeds = feedsOf(p)
	if _, old, err := r.ledger.Expected(ctx, day); err != nil {
		return false, err
	} else if old != p.hash {
		if err := r.ledger.PutExpected(ctx, day, p.hash, p.keys); err != nil {
			return false, err
		}
	}
	closes, err := r.putWindows(ctx, p, sess)
	if err != nil {
		return false, err
	}

	present, err := r.presentFor(ctx, day, p, p.keys)
	if err != nil {
		return false, err
	}
	due, complete := dueJobsOf(p, present)
	done, err := r.runJobs(ctx, newDayCtx(day, p, sess, false), due, closes)
	if err != nil {
		return false, err
	}
	if len(due.order) > 0 && slices.ContainsFunc(p.keys, func(k contracts.ExpectedKey) bool {
		_, ledger := ledgeredOf(p.job[k])
		return !ledger
	}) {
		if err := r.askAfterData(ctx, day, len(present)); err != nil {
			return false, err
		}
	}
	if r.planFailedOpen(p, sess) {
		wake.add(waitEntry{job: p.failed[0].ID(), whole: true, at: r.clk.Now().Add(wakeRetry), reason: wakeForRetry})
		done = false
	}
	// A time of the ledger holds the day open: it is judged again then.
	later, err := r.noteLedger(ctx, wake, day, p)
	if err != nil {
		return false, err
	}
	if complete && done && !later {
		return true, nil
	}
	return false, r.noteWake(ctx, wake, day, p, sess, closes)
}

// dueJobs are the jobs with a missing key that is not held, in the order of their first key, and the keys of each by job id.
type dueJobs struct {
	order []contracts.Job
	keys  map[string][]contracts.ExpectedKey
}

// dueJobsOf groups the keys that are missing and not held by their job; complete is false when a held key is missing.
func dueJobsOf(p plan, present map[contracts.ExpectedKey]store.PresentStatus) (due dueJobs, complete bool) {
	complete = true
	due.keys = map[string][]contracts.ExpectedKey{}
	for _, k := range p.keys {
		if _, ok := present[k]; ok {
			continue
		}
		if p.held[k] {
			complete = false
			continue
		}
		id := p.job[k].ID()
		if _, seen := due.keys[id]; !seen {
			due.order = append(due.order, p.job[k])
		}
		due.keys[id] = append(due.keys[id], k)
	}
	return due, complete
}

// runJobs runs one goroutine per due job, the keys of a job in order, and returns when all of them and the
// dependents they triggered have returned; it reports whether every key of the jobs is marked.
func (r *reconciler) runJobs(
	ctx context.Context, dc *dayCtx, due dueJobs, closes map[string]time.Time,
) (bool, error) {
	for _, j := range due.order {
		dc.setPending(j.ID())
	}
	turns := make([]jobTurn, len(due.order))
	var wg sync.WaitGroup
	for i, j := range due.order {
		wg.Go(func() {
			turns[i] = r.reconcileJob(ctx, dc, j, due.keys[j.ID()], closes)
		})
	}
	wg.Wait()
	dc.wg.Wait()
	if err := dc.firstErr(); err != nil {
		return false, err
	}
	complete := true
	var skipped []contracts.ExpectedKey
	for i, t := range turns {
		if t.err != nil {
			return false, t.err
		}
		if !t.skipped {
			complete = complete && t.complete
		} else {
			skipped = append(skipped, due.keys[due.order[i].ID()]...)
		}
	}
	if len(skipped) == 0 {
		return complete, nil
	}
	// A job left to the end of its upstream or found locked may have been run by that trigger.
	now, err := r.presentOn(ctx, dc.day)
	if err != nil {
		return false, err
	}
	for _, k := range skipped {
		if _, ok := now[k]; !ok {
			complete = false
		}
	}
	return complete, nil
}

// putWindows puts the window of every dataset of the plan and returns the close of each. A dataset that keys of
// several calendars share gets the open of its first key and the latest close among its keys, whatever the order
// of the keys; each window is read from the session of the calendar of the job that planned the key.
func (r *reconciler) putWindows(ctx context.Context, p plan, sess daySessions) (map[string]time.Time, error) {
	byDataset := map[string]store.Window{}
	var order []string
	for _, k := range p.keys {
		w, ok := windowFor(ruleOf(p.job[k], r.rule), k.DatasetID, sess[r.jobCalendar(p.job[k])])
		if !ok {
			continue
		}
		have, seen := byDataset[k.DatasetID]
		if !seen {
			order = append(order, k.DatasetID)
		} else if !w.CloseAt.After(have.CloseAt) {
			continue
		} else {
			w.OpenAt = have.OpenAt
		}
		byDataset[k.DatasetID] = w
	}
	closes := map[string]time.Time{}
	for _, id := range order {
		w := byDataset[id]
		closes[id] = w.CloseAt
		if err := r.ledger.PutWindow(ctx, w); err != nil {
			return nil, err
		}
	}
	return closes, nil
}

// crashBrake is the number of crashed or abandoned_stop runs of one key that stops it (Decision 7).
const crashBrake = 3

// retryBeforeCloseCap is the number of retryable runs of one key that ended before the window close after which
// no new run starts before the close (a trial value, owner direction 2026-11-24: 6 runs at the 15-minute rhythm
// is about 90 minutes; IBKR account safety). The key is then ended and upstreamEnded releases its dependents;
// after the close the late run is unchanged.
const retryBeforeCloseCap = 6

// isCrash reports whether run ended without a verdict: crashed (a lapsed lease) or abandoned_stop.
// Such a run does not count toward the two-run cap; three of them stop the key.
func isCrash(run store.Run) bool {
	return run.ReasonCode == reasonCrashed || run.ReasonCode == reasonAbandonedStop
}

// noRun reports whether run is no run for any counter: a console_stop or an ordered_stop run is no attempt,
// no crash strike and hides no earlier run.
func noRun(run store.Run) bool {
	return run.ReasonCode == reasonConsoleStop || run.ReasonCode == reasonOrderedStop
}

// isRetryable reports whether run ended with a retryable error that is not a crash.
func isRetryable(run store.Run) bool {
	return run.Status == store.RunDone && run.ErrorCode == string(contracts.Retryable) && !isCrash(run)
}

// lastEmptyFinish is the newest FinishedAt of an empty_before_close run, zero when there is none.
func lastEmptyFinish(runs []store.Run) time.Time {
	var last time.Time
	for _, run := range runs {
		if run.ReasonCode == reasonEmptyBeforeClose && run.FinishedAt.After(last) {
			last = run.FinishedAt
		}
	}
	return last
}

// endedBeforeClose reports whether run finished before closeAt; false when either time is zero.
// A retryable run for which it is true does not count (nextAttempt) and does not expire the key
// (closeRow row 3): the key gets one late run first.
func endedBeforeClose(run store.Run, closeAt time.Time) bool {
	return !closeAt.IsZero() && !run.FinishedAt.IsZero() && run.FinishedAt.Before(closeAt)
}

// retriesBeforeClose counts the retryable runs of a key that ended before closeAt.
func retriesBeforeClose(runs []store.Run, closeAt time.Time) int {
	n := 0
	for _, run := range runs {
		if isRetryable(run) && endedBeforeClose(run, closeAt) {
			n++
		}
	}
	return n
}

// nextAttempt decides whether a run starts for a missing key (Decisions 7 and 8). A run counts
// when it is a verdict: partial, or done (a Permanent error, a false Postcondition, a retryable
// error with no window). Runs that are empty_before_close, retryable before the close, crashed
// or abandoned_stop do not count; before the close, an empty_before_close run also holds the key
// back until emptyRetryGap has passed since the newest one finished. A run starts when no run is
// running, fewer than two runs count, the key is not stopped by the brake (three crashed or
// abandoned_stop runs: crashed_repeatedly, written by expireIfClosed at the close) and either no
// run counts or the latest counted run is RunPartial: the second run is only for a partial. A
// running run with a live lease is pending: nothing starts. A lapsed one is returned as crashed (it does not count) and the key goes on by
// the same rule. Before the close no run starts once retryBeforeCloseCap retryable runs have ended before it.
// closeAt is the close of the key's dataset window, zero when it has none.
func (r *reconciler) nextAttempt(runs []store.Run, closeAt time.Time) (crashed *store.Run, start bool, reason string) {
	return r.nextAttemptDue(runs, closeAt, time.Time{})
}

// notAnAttempt reports whether run is no attempt of a key that has a due time: it ended before dueAt, or it ended
// without a usable row. Neither stops the scheduled run (a key that has a usable row is present and never gets here).
func notAnAttempt(run store.Run, dueAt time.Time) bool {
	if dueAt.IsZero() || run.Status != store.RunDone {
		return false
	}
	if !run.FinishedAt.IsZero() && run.FinishedAt.Before(dueAt) {
		return true
	}
	return run.ErrorCode == "" && run.UsableN == 0
}

// nextAttemptDue is nextAttempt for a key with its own due time dueAt (zero when it has none).
func (r *reconciler) nextAttemptDue(runs []store.Run, closeAt, dueAt time.Time) (crashed *store.Run, start bool, reason string) {
	now := r.clk.Now()
	closeAt = effectiveClose(closeAt, dueAt)
	if !closeAt.IsZero() && now.After(closeAt) {
		reason = reasonLate
	}
	beforeClose := !closeAt.IsZero() && now.Before(closeAt)
	crashes, counted := 0, 0
	var latest *store.Run
	for i, run := range runs {
		switch {
		case run.Status == store.RunRunning:
			if !run.LeaseUntil.Before(now) {
				return nil, false, ""
			}
			if crashed == nil {
				crashed = &runs[i]
			}
		case isCrash(run):
			crashes++
		case noRun(run): // a console_stop or ordered_stop run is no attempt and no crash
		case run.ReasonCode == reasonEmptyBeforeClose, keptRetryable(run), isRetryable(run) && endedBeforeClose(run, closeAt):
		case notAnAttempt(run, dueAt):
		default:
			counted++
			latest = &runs[i]
		}
	}
	if crashed != nil {
		crashes++
	}
	if crashes >= crashBrake || counted >= 2 || (latest != nil && latest.Status != store.RunPartial) {
		return crashed, false, ""
	}
	if heldBack(runs, closeAt, now, beforeClose) {
		return crashed, false, ""
	}
	return crashed, true, reason
}

// closeRow picks the row of the Close table of Decision 8 for the runs of a missing key whose
// window has closed: the index of the run to rewrite, the reason it gets, or ok false when no
// row matches. Retryable runs are not counted by rows 2 and 4, and a console_stop run is no run at all
// for any row: a newest console_stop row never hides an earlier retryable run.
func closeRow(runs []store.Run, closeAt, dueAt time.Time) (idx int, reason string, ok bool) {
	crashes, latest := 0, -1
	lastCrash, newest := -1, -1 // newest: the last run that is not console_stop
	for i, run := range runs {
		if !noRun(run) {
			newest = i
		}
		switch {
		case noRun(run): // console_stop and ordered_stop rows are skipped by every row
		case isCrash(run):
			crashes++
			lastCrash = i
		case run.ReasonCode == reasonEmptyBeforeClose, keptRetryable(run), isRetryable(run):
		case notAnAttempt(run, dueAt): // ended before the key was due: no verdict
		default:
			latest = i
		}
	}
	switch {
	case crashes >= crashBrake: // row 1 wins over row 2
		return lastCrash, reasonCrashedRepeatedly, true
	case latest >= 0 && runs[latest].Status == store.RunPartial: // row 2
		return latest, closedReason(runs[latest]), true
	case newest >= 0 && isRetryable(runs[newest]) && !endedBeforeClose(runs[newest], closeAt): // row 3
		return newest, closedReason(runs[newest]), true
	case latest >= 0: // row 4: done without a mark
		return latest, closedReason(runs[latest]), true
	}
	return 0, "", false
}

// closedReason is partial when run stored usable rows, else expired.
func closedReason(run store.Run) string {
	if run.UsableN > 0 {
		return reasonPartial
	}
	return reasonExpired
}

// expireIfClosed closes a missing key at its window close by the Close table of Decision 8:
// the key becomes no_value and the run the row names is explained (crashed_repeatedly or
// expired). A key with a running run, with no window, or that no row matches is left alone.
// It reports whether it closed the key.
func (r *reconciler) expireIfClosed(
	ctx context.Context, runs []store.Run, closeAt, dueAt time.Time, day contracts.Day, k contracts.ExpectedKey,
) (bool, error) {
	closeAt = effectiveClose(closeAt, dueAt)
	if len(runs) == 0 || closeAt.IsZero() || r.clk.Now().Before(closeAt) {
		return false, nil
	}
	for _, run := range runs {
		if run.Status == store.RunRunning {
			return false, nil
		}
	}
	idx, reason, ok := closeRow(runs, closeAt, dueAt)
	if !ok {
		return false, nil
	}
	// The caller's marks may be old: the run of an earlier key, or of another job, may have filled this one
	// (markRecovered). A key marked by now is left as it is.
	present, err := r.presentOn(ctx, day)
	if _, marked := present[k]; err != nil || marked {
		return marked, err
	}
	run := runs[idx]
	run.ReasonCode = reason
	if err := r.ledger.RecordRun(ctx, run); err != nil {
		return false, err
	}
	if err := r.ledger.MarkPresent(ctx, day, k, store.StatusNoValue); err != nil {
		return false, err
	}
	r.board.mark(day, k)
	return true, nil
}

func (r *reconciler) markCrashed(ctx context.Context, run store.Run) error {
	run.Status = store.RunDone
	run.FinishedAt = r.clk.Now()
	run.ErrorCode = string(contracts.Retryable)
	run.ReasonCode = reasonCrashed
	return r.ledger.RecordRun(ctx, run)
}

// run starts run number seq of k through the key runner; it reports whether k is now marked.
func (r *reconciler) run(
	ctx context.Context, job contracts.Job, day contracts.Day, k contracts.ExpectedKey, seq int, closeAt time.Time, reason string,
) (store.Run, bool, error) {
	rec, err := r.kr.RunKey(ctx, job, day, k, seq, closeAt, deadlineFor(job, closeAt, r.clk.Now()), reason)
	if err != nil {
		return rec, false, err
	}
	present, err := r.presentOn(ctx, day)
	if err != nil {
		return rec, false, err
	}
	_, marked := present[k]
	return rec, marked, nil
}

// holdLease takes ops.run_lease under owner and, with a SchedulerLedger, renews it every 30 s of the
// clock until release is called. A failed renewal cancels the returned context and its
// error becomes the result of the call. release stops the renewal and frees the lease even
// when ctx was cancelled (a drain); it sets *errp when the call had no error of its own.
// After a lost fence only a backfill's lease is freed, see releaseLease.
func (r *reconciler) holdLease(ctx context.Context, owner string) (context.Context, func(errp *error), error) {
	lease, err := r.ledger.Acquire(ctx, owner, leaseTTL)
	if err != nil {
		return ctx, nil, err
	}
	wctx := context.WithoutCancel(ctx)
	runCtx, cancel := context.WithCancel(ctx)
	var (
		mu       sync.Mutex
		renewErr error
		stop     = func() {}
	)
	if r.sched != nil {
		stop = every(runCtx, r.fclk, func() bool {
			mu.Lock()
			defer mu.Unlock()
			l, err := r.sched.RenewLease(wctx, lease, leaseTTL)
			if err != nil {
				renewErr = err
				cancel()
				return false
			}
			lease = l
			return true
		})
	}
	return runCtx, func(errp *error) {
		stop()
		cancel()
		mu.Lock()
		defer mu.Unlock()
		r.releaseLease(ctx, lease)
		if renewErr != nil && *errp == nil {
			*errp = renewErr
		}
	}, nil
}

// releaseLease frees lease, also under a cancelled ctx. After a lost fence the lease of the shared owner stays:
// another scheduler may hold the fence and that lease by now, and the next holder renews it under the same name.
// A backfill's owner is random, so its release can delete no lease but its own, which would otherwise keep the
// next holder out until it expires.
func (r *reconciler) releaseLease(ctx context.Context, lease store.Lease) {
	if lease.Owner == owner && errors.Is(context.Cause(ctx), shared.ErrFenceLost) {
		return
	}
	_ = r.ledger.Release(context.WithoutCancel(ctx), lease)
}
