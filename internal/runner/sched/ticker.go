package sched

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/jonboulle/clockwork"
)

// The errors Run returns instead of exiting; the exit code is cmd/ot's.
var (
	// ErrFenceLost: the instance fence was lost (its connection died). cmd/ot exits non-zero.
	ErrFenceLost = errors.New("sched: instance fence lost")
	// ErrLoopFrozen: the loop did not turn for 60 seconds of the clock. cmd/ot exits non-zero.
	ErrLoopFrozen = errors.New("sched: loop frozen")
	// ErrExecutableChanged: the executable identity changed; the ticker drained. cmd/ot exits 75.
	ErrExecutableChanged = errors.New("sched: executable replaced")
)

const (
	firstTickDelay = 10 * time.Minute // a Reconcile runs at start + 10 minutes whatever the start turn found
	tickEvery      = 15 * time.Minute // after it, the executable and the left-out jobs are looked at this often
	ceiling        = 30 * time.Second // the loop wakes at least this often
	refreshEvery   = time.Hour        // the schedule is recomputed at least this often
	busyRetry      = 5 * time.Second  // a due turn that found the worker busy is retried after this
	drainGrace     = 30 * time.Second // the worker may finish its task this long after a stop
	killGrace      = 5 * time.Second  // after the cancel the worker gets this long to return
	frozenAfter    = 60 * time.Second // a loop that has not turned this long is frozen
	watchdogPoll   = 200 * time.Millisecond
	frozenPolls    = 5 // polls in a row that must read frozen: a jump of the clock must not look like a freeze

	reconcileTimeout = 2 * time.Hour
	probeTimeout     = time.Minute
	syncTimeout      = 2 * time.Minute
	ledgerTimeout    = 30 * time.Second
	tickHookTimeout  = time.Minute

	scheduleLookback = 24 * time.Hour // starts are computed from now minus this, so a window in progress is seen
	scheduleDays     = 4
	defaultCalendar  = instrumentclass.CalendarUS // the calendar the reconciler walks when its rule names none
)

// New builds the scheduler ticker; it has the type runner.NewSchedulerFunc. fence is held already
// (cmd/ot took it): the ticker never locks, it watches Lost and closes the fence on drain. The loop
// goroutine only reads the clock and the published schedule; every ledger, calendar, probe,
// Reconcile and Sync call runs on the one worker goroutine under its own timeout. A ConsoleClaimer reconciler's
// ClaimConsole runs on a console goroutine of its own, never on the loop or the worker, and each ConsoleRun in a goroutine under the console context.
func New(fence store.Fence, sched store.SchedulerLedger, ops store.OpsLedger, cal clock.Calendar, clk clockwork.Clock, rec runner.Reconciler, gaps runner.GapSyncer, jobs []contracts.Job, disabled map[string]string, exe runner.ExecIdentityFunc) runner.Scheduler { //nolint:lll // the signature is fixed by runner.NewSchedulerFunc
	t := &ticker{
		fence: fence, sched: sched, ops: ops, cal: cal, clk: clk, rec: rec, gaps: gaps, jobs: jobs, exe: exe,
		disabled:   maps.Clone(disabled),
		tasks:      make(chan turn, 1),
		wake:       make(chan struct{}, 1),
		consoleSig: make(chan struct{}, 1),
		group:      newJobGroup(clk),
	}
	if t.disabled == nil {
		t.disabled = map[string]string{}
	}
	t.claimer, _ = rec.(runner.ConsoleClaimer)
	if t.claimer == nil { // the claimer wins when the reconciler has both
		t.turner, _ = rec.(runner.ConsoleTurner) //nolint:staticcheck // SA1019: ConsoleTurner stays until a later design deletes it
	}
	t.log = slog.Default()
	t.known = t.probeKnown()
	t.lastTick.Store(clk.Now().UnixNano())
	t.held.Store(true)
	return t
}

// turn is one worker task. A reconcile turn probes, refreshes and reconciles day; the others refresh
// only when the schedule is stale, and one with probe becomes a reconcile turn when a left-out job is back.
// One with slot then checks those jobs alone, unless it became a reconcile turn.
type turn struct {
	reconcile bool
	reason    string // why a reconcile turn runs
	req       shared.Request
	probe     bool
	day       contracts.Day
	slot      []string // the jobs of a slot check; never set with reconcile
	repause   bool     // probe the paused jobs; one that is back makes this a reconcile turn
	console   bool     // one turn of the request queue; never set with reconcile or slot
	query     bool     // ask the ledger for the due items (dueQuery)
	audit     bool     // the daily audit of the ledger (dueQuery)
}

type ticker struct {
	fence   store.Fence
	sched   store.SchedulerLedger
	ops     store.OpsLedger
	cal     clock.Calendar
	clk     clockwork.Clock
	rec     runner.Reconciler
	turner  runner.ConsoleTurner  //nolint:staticcheck // SA1019: ConsoleTurner stays until a later design deletes it; rec when it has it and no claimer
	claimer runner.ConsoleClaimer // rec when it has the optional method; the console goroutine calls it
	gaps    runner.GapSyncer
	jobs    []contracts.Job
	exe     runner.ExecIdentityFunc

	known map[string]bool // the calendars of the jobs, other than defaultCalendar, that answered at construction
	log   *slog.Logger

	disabled map[string]string // owned by the worker goroutine once Run has started
	// pausedReason is set before Run (WithPausedReason); paused says that a job of disabled has it.
	pausedReason string
	paused       atomic.Bool

	// The last refresh, owned by the worker like disabled; a zero refreshedAt makes the next turn refresh.
	refreshedAt  time.Time
	refreshedDay contracts.Day
	// written are the job states of the last successful write; nil before it.
	written *[]store.JobState
	fullOn  contracts.Day // the UTC date of the last full check that succeeded
	// memo holds the calendar answers of the refreshes since memoAt, for one day and refreshEvery at most.
	memo   memoCalendar
	memoAt time.Time

	lastTick atomic.Int64 // UnixNano of the last loop turn, or of construction
	ticks    atomic.Uint64
	held     atomic.Bool
	busy     atomic.Bool
	starts   atomic.Pointer[[]Start] // the schedule published by the worker
	covered  atomic.Int64            // UnixNano of the loop's mark, published for the slot hold
	wakeAt   atomic.Pointer[wakeUp]  // what the last check asked for; nil while a check runs
	tasks    chan turn
	wake     chan struct{} // the worker published a new schedule
	// consoleSig is the loop's console turn for the console goroutine: a non-blocking send, so a signal
	// during a claim is kept as one pending signal.
	consoleSig chan struct{}
	group      *jobGroup // the runs of a DetachedReconciler
	// due, set by Run from rec, makes the ticker run by the ledger.
	due dueQuery
}

func (t *ticker) LastTick() time.Time { return time.Unix(0, t.lastTick.Load()).UTC() }
func (t *ticker) FenceHeld() bool     { return t.held.Load() }

// Run loops until ctx ends (nil after the drain), the fence is lost (ErrFenceLost), the loop freezes
// (ErrLoopFrozen) or the executable is replaced (ErrExecutableChanged).
func (t *ticker) Run(ctx context.Context) error {
	first, err := t.exe()
	if err != nil {
		return err
	}
	start := t.clk.Now()
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	workCtx, cancelWork := context.WithCancelCause(context.WithoutCancel(ctx))
	defer cancelWork(nil)
	// The console context outlives runCtx like workCtx: the drain below cancels it, a lost fence at once.
	consoleCtx, cancelConsole := context.WithCancelCause(context.WithoutCancel(ctx))
	defer cancelConsole(nil)
	defer t.group.cancel(nil)

	fail := make(chan error, 4)
	go t.watchFence(runCtx, stop, func(c error) { cancelWork(c); cancelConsole(c); t.group.cancel(c) }, fail)
	go t.watchdog(runCtx, fail)
	workerDone := make(chan struct{})
	go t.worker(runCtx, workCtx, workerDone)
	consoleDone := make(chan struct{})
	go t.console(runCtx, consoleCtx, consoleDone)
	loopDone := make(chan error, 1)
	loop, listenDone := t.chooseLoop(runCtx)
	go func() { loopDone <- loop(runCtx, start, first) }()

	var runErr error
	select {
	case runErr = <-loopDone:
		select {
		case e := <-fail:
			runErr = e
		default:
		}
	case runErr = <-fail:
	}
	stop()
	if errors.Is(runErr, ErrLoopFrozen) {
		cancelWork(nil)
		cancelConsole(nil)
		t.group.cancel(nil)
		return t.finish(runErr)
	}
	// Drain: the worker and the console runs finish within the grace, then they are cancelled.
	allDone := make(chan struct{})
	go func() {
		<-workerDone
		<-consoleDone
		<-listenDone
		<-t.group.done()
		close(allDone)
	}()
	if !t.waitDone(allDone, drainGrace) {
		// An ordered stop (an interrupt, a replaced executable) says so to the runs it cuts; a lost fence does not.
		if runErr == nil || errors.Is(runErr, ErrExecutableChanged) {
			cancelWork(shared.ErrOrderedStop)
			t.group.cancel(shared.ErrOrderedStop)
		} else {
			cancelWork(nil)
			t.group.cancel(nil)
		}
		cancelConsole(nil)
		if !t.waitDone(allDone, killGrace) && errors.Is(runErr, ErrFenceLost) {
			runErr = ErrLoopFrozen // work that will not stop: only the end of the process stops its writes
		}
	}
	return t.finish(runErr)
}

// finish closes the fence and returns runErr, or the close error when there is none.
func (t *ticker) finish(runErr error) error {
	if err := t.fence.Close(); runErr == nil {
		return err
	}
	return runErr
}

// waitDone waits on the clock until done closes (true) or d passes (false).
func (t *ticker) waitDone(done <-chan struct{}, d time.Duration) bool {
	tm := t.clk.NewTimer(d)
	defer tm.Stop()
	select {
	case <-done:
		return true
	case <-tm.Chan():
		return false
	}
}

func (t *ticker) watchFence(ctx context.Context, stop context.CancelFunc, cut context.CancelCauseFunc, fail chan<- error) {
	select {
	case <-t.fence.Lost():
		t.held.Store(false)
		cut(shared.ErrFenceLost) // no job runs after the fence is lost
		fail <- ErrFenceLost
		stop()
	case <-ctx.Done():
	}
}

// watchdog reports ErrLoopFrozen when the turn counter has not moved between polls and the last
// turn is frozenAfter or more behind the clock. It polls on real time, so it holds no waiter of the
// injected clock; frozenPolls polls in a row keep a jump of the clock, or a starved loop, from reading as a freeze.
func (t *ticker) watchdog(ctx context.Context, fail chan<- error) {
	poll := time.NewTicker(watchdogPoll)
	defer poll.Stop()
	seen, strikes := t.ticks.Load(), 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
		}
		n := t.ticks.Load()
		if n != seen || t.clk.Now().Sub(t.LastTick()) < frozenAfter {
			seen, strikes = n, 0
			continue
		}
		if strikes++; strikes >= frozenPolls {
			fail <- ErrLoopFrozen
			return
		}
	}
}

// loop is the one waiting goroutine. It calls no ledger, calendar, broker or job.
func (t *ticker) loop(ctx context.Context, start time.Time, first string) error {
	// nextTick is the next look at the executable and the left-out jobs; the first one, at firstCheck, also reconciles.
	firstCheck := start.Add(firstTickDelay)
	nextTick, mark, lastTurn, skipped := firstCheck, start, start, false
	nextPaused := start.Add(pausedProbeEvery) // the next look at the paused jobs
	t.covered.Store(mark.UnixNano())
	// The first turn reconciles the start day: a process that lives under firstTickDelay still plans
	// a key that is inside its window and not done, and a start after the close only expires it.
	t.submit(turn{reconcile: true, reason: reasonStart, day: dayOf(start)})
	for {
		now := t.clk.Now()
		fire, stopTimer := t.timer(now, t.pausedWait(now, nextPaused, t.waitFor(now, lastTurn, nextTick, mark, skipped), skipped))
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
		tickDue := !now.Before(nextTick)
		if tickDue {
			if id, err := t.exe(); err == nil && id != first {
				return ErrExecutableChanged
			}
		}
		skipped = false
		reason := t.checkDue(mark, now, firstCheck)
		slot := t.slotOnly(mark, now, firstCheck)
		reconcile := reason != "" && slot == nil
		// A due slot or check goes before a waiting request: the request turn is for a wake with neither.
		if t.claimer != nil {
			select { // the console turn: a signal, no ledger call here
			case t.consoleSig <- struct{}{}:
			default:
			}
		}
		tn := turn{reconcile: reconcile, reason: reason, probe: tickDue, day: dayOf(now), slot: slot, console: reason == "" && t.turner != nil}
		tn.req = t.request(mark, now, firstCheck)
		tn.repause = t.pausedDue(now, nextPaused)
		if !t.submit(tn) {
			skipped = reason != "" || tn.repause
			continue
		}
		nextPaused = nextPausedProbe(now, nextPaused, tn.repause || tickDue)
		if tickDue {
			for !nextTick.After(now) {
				nextTick = nextTick.Add(tickEvery)
			}
		}
		if reconcile && !now.Before(firstCheck) {
			firstCheck = time.Time{} // done
		}
		if reason != "" {
			mark = now // this check covers every start up to now
			t.covered.Store(mark.UnixNano())
		}
	}
}

// checkDue is why a Reconcile is due now, "" when none is: the check after the start (firstCheck, zero once
// done), a job start after mark, or the wake-up the last check asked for.
func (t *ticker) checkDue(mark, now, firstCheck time.Time) string {
	up := t.wakeAt.Load()
	switch {
	case !firstCheck.IsZero() && !now.Before(firstCheck):
		return reasonStart
	case t.slotDue(mark, now):
		return reasonDue
	case up != nil && !up.at.After(now):
		return up.reason
	case t.woken():
		return reasonInput
	}
	return ""
}

// waitFor is the time to the next of the next tick, the wake-up, the next slot start and the ceiling after the
// last turn, from now; a wake for a new schedule does not postpone the ceiling.
func (t *ticker) waitFor(now, lastTurn, nextTick, mark time.Time, skipped bool) time.Duration {
	if skipped {
		return busyRetry
	}
	wait := min(lastTurn.Add(ceiling).Sub(now), nextTick.Sub(now))
	if up := t.wakeAt.Load(); up != nil {
		wait = min(wait, up.at.Sub(now))
	}
	if at, ok := t.nextSlot(mark); ok {
		wait = min(wait, at.Sub(now))
	}
	return max(wait, 0)
}

// timer returns a channel that fires after d of the clock from now, and the function that stops it. It
// fires at once, without a waiter on the clock, when d is zero or when the clock moved d or more between
// reading now and creating the timer (a timer made after that jump would sleep another d).
func (t *ticker) timer(now time.Time, d time.Duration) (<-chan time.Time, func()) {
	if d > 0 {
		tm := t.clk.NewTimer(d)
		if t.clk.Now().Sub(now) < d {
			return tm.Chan(), func() { tm.Stop() }
		}
		tm.Stop()
	}
	c := make(chan time.Time, 1)
	c <- t.clk.Now()
	return c, func() {}
}

// nextSlot is the first published start after mark.
func (t *ticker) nextSlot(mark time.Time) (time.Time, bool) {
	p := t.starts.Load()
	if p == nil {
		return time.Time{}, false
	}
	for _, s := range *p {
		if s.At.After(mark) {
			return s.At, true
		}
	}
	return time.Time{}, false
}

func (t *ticker) slotDue(mark, now time.Time) bool {
	at, ok := t.nextSlot(mark)
	return ok && !at.After(now)
}

// submit hands tn to the worker unless it is busy; it never blocks.
func (t *ticker) submit(tn turn) bool {
	if !t.busy.CompareAndSwap(false, true) {
		return false
	}
	if tn.reconcile {
		t.wakeAt.Store(nil) // the check will say anew
	}
	t.tasks <- tn
	return true
}

func (t *ticker) worker(runCtx, workCtx context.Context, done chan<- struct{}) {
	defer close(done)
	for {
		select {
		case <-runCtx.Done():
			return
		case tn := <-t.tasks:
			t.runTurn(workCtx, tn)
			t.paused.Store(t.anyPaused())
			t.busy.Store(false)
		}
	}
}

// console is the console goroutine. On each signal of the loop it calls ClaimConsole under ctx, one
// call at a time, and runs every ConsoleRun it returns in a goroutine of its own under ctx. After
// runCtx ends it returns once the runs have returned (Run bounds the wait by cancelling ctx). A
// ConsoleRun touches nothing the worker owns.
func (t *ticker) console(runCtx, ctx context.Context, done chan<- struct{}) {
	defer close(done)
	if t.claimer == nil {
		return
	}
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		select {
		case <-runCtx.Done():
			return
		case <-t.consoleSig:
		}
		runs, err := t.claimer.ClaimConsole(ctx)
		if err != nil {
			t.log.Error("console claim failed", slog.String("kind", "error"))
		}
		for _, r := range runs {
			wg.Go(func() { r(ctx) })
		}
	}
}

// runTurn is the worker task. Errors are not fatal: the next turn tries again, and the gap syncer
// and ops.scheduler_job show what is missing.
func (t *ticker) runTurn(ctx context.Context, tn turn) {
	if t.due != nil {
		t.runDueTurn(ctx, tn)
		return
	}
	switch {
	case tn.reconcile:
		t.probe(ctx)
	case tn.probe && len(t.disabled) > 0:
		t.reprobe(ctx, &tn, t.probe)
	case tn.repause:
		t.reprobe(ctx, &tn, t.probePaused)
	}
	// A job is enabled only by the probe of a reconcile turn, so that turn covers the change.
	if tn.reconcile || tn.day != t.refreshedDay || t.refreshedAt.IsZero() || t.clk.Now().Sub(t.refreshedAt) >= refreshEvery {
		t.refresh(ctx)
		t.refreshedDay = tn.day
	}
	if tn.reconcile {
		started := t.clk.Now()
		wctx, walk := t.walkFor(ctx, tn)
		failed := t.reconcileAndSync(wctx, tn.day)
		t.finishCheck(tn.reason, started, failed, walk)
	} else if len(tn.slot) > 0 {
		t.checkSlot(ctx, tn.day, tn.slot)
	}
	if tn.console && t.turner != nil {
		if _, err := t.turner.ConsoleTurn(ctx, t.slotHold); err != nil {
			t.log.Error("console turn failed", slog.String("kind", "error"))
		}
	}
}

// slotHold is the runner.SlotHold of a console turn. It reads the schedule the worker published: the
// first start of an enabled job after the loop's published mark and not after now+bound is held, which
// takes in a start inside (now, now+bound] and an earlier one the loop has not yet marked covered. A
// schedule not yet published is held with no job.
func (t *ticker) slotHold(bound time.Duration) (string, time.Time, bool) {
	p := t.starts.Load()
	if p == nil {
		return "", time.Time{}, true
	}
	now := t.clk.Now()
	mark, limit := time.Unix(0, t.covered.Load()), now.Add(bound)
	for _, s := range *p {
		if s.At.After(mark) && !s.At.After(limit) {
			return s.JobID, s.At, true
		}
	}
	return "", time.Time{}, false
}

var _ runner.SlotHold = (*ticker)(nil).slotHold

// refresh recomputes the schedule of the enabled jobs, publishes it and writes ops.scheduler_job when
// the job states changed.
func (t *ticker) refresh(ctx context.Context) {
	now := t.clk.Now()
	slots := t.slots()
	cctx, cancel := context.WithTimeout(ctx, ledgerTimeout)
	defer cancel()
	// The starts and the states share the answers; cal is the worker's, like disabled.
	cal := t.cal
	if t.memo.seen == nil || dayOf(now) != dayOf(t.memoAt) || now.Sub(t.memoAt) >= refreshEvery {
		t.memo, t.memoAt = newMemoCalendar(cal), now
	}
	t.cal = t.memo
	defer func() {
		t.memo.forgetErrors()
		t.cal = cal
	}()
	starts, err := nextStarts(cctx, t.cal, slots, now.Add(-scheduleLookback), scheduleDays, t.known, t.log)
	t.refreshedAt = now
	if err != nil {
		t.refreshedAt = time.Time{} // the next turn tries again
		if p := t.starts.Load(); p != nil {
			starts = *p
		}
	}
	t.publish(starts)
	t.write(cctx, t.states(cctx, now, slots, starts))
}

// publish hands starts to the loop and wakes it when they differ from the published ones.
func (t *ticker) publish(starts []Start) {
	if p := t.starts.Load(); p != nil && slices.EqualFunc(*p, starts, sameStart) {
		return
	}
	t.starts.Store(&starts)
	select {
	case t.wake <- struct{}{}:
	default:
	}
}

// write puts states unless they are the ones written last. It is best effort: a failed write is not
// recorded, so the next refresh writes again.
func (t *ticker) write(ctx context.Context, states []store.JobState) {
	if t.written != nil && slices.EqualFunc(*t.written, states, sameState) {
		return
	}
	if err := t.sched.PutJobStates(ctx, states); err == nil {
		t.written = &states
	}
}

func sameStart(a, b Start) bool { return a.JobID == b.JobID && a.At.Equal(b.At) }

func sameState(a, b store.JobState) bool {
	return a.JobID == b.JobID && a.NextStart.Equal(b.NextStart) && a.WindowEnd.Equal(b.WindowEnd) &&
		a.RestartSensitive == b.RestartSensitive && a.DisabledReason == b.DisabledReason
}

// slots are the plain schedules of the jobs that are not left out.
func (t *ticker) slots() []runner.Slot {
	var out []runner.Slot
	for _, j := range t.jobs {
		rules := runner.RulesOf(j)
		if !rules.Scheduled {
			continue
		}
		if _, off := t.disabled[j.ID()]; off {
			continue
		}
		out = append(out, runner.Slot{JobID: j.ID(), CalendarID: rules.Calendar, Anchor: rules.Anchor, Zone: rules.Zone,
			Offset: rules.Offset, Every: rules.Every, Span: rules.Span})
	}
	return out
}

// states is one row per job: its next start, the end of the window it is in or next opens, whether a
// restart must be avoided, and why it is left out.
func (t *ticker) states(ctx context.Context, now time.Time, slots []runner.Slot, starts []Start) []store.JobState {
	slotOf := map[string]runner.Slot{}
	for _, s := range slots {
		slotOf[s.JobID] = s
	}
	out := make([]store.JobState, 0, len(t.jobs))
	for _, j := range t.jobs {
		st := store.JobState{JobID: j.ID(), DisabledReason: t.disabled[j.ID()]}
		st.RestartSensitive = runner.RulesOf(j).RestartSensitive
		for _, s := range starts {
			if s.JobID != j.ID() {
				continue
			}
			if st.NextStart.IsZero() && s.At.After(now) {
				st.NextStart = s.At
			}
			if st.WindowEnd.IsZero() {
				if end := t.windowEnd(ctx, j, slotOf[j.ID()].CalendarID, s.At); end.After(now) {
					st.WindowEnd = end
				}
			}
		}
		out = append(out, st)
	}
	return out
}

// windowEnd is the close of the window of the day of at: the session close of the calendar of the job
// plus the close offset of its window. It is zero when the day is no session.
func (t *ticker) windowEnd(ctx context.Context, j contracts.Job, calendarID string, at time.Time) time.Time {
	var closeOffset time.Duration
	if w := runner.RulesOf(j).Window; w != nil {
		if w.CalendarID != "" {
			calendarID = w.CalendarID
		}
		closeOffset = w.CloseOffset
	}
	if calendarID == "" {
		calendarID = defaultCalendar
	}
	s, err := t.cal.Session(ctx, calendarID, dayOf(at))
	if err != nil || !s.IsSession {
		return time.Time{}
	}
	return s.CloseAt.Add(closeOffset)
}

// reconcileAndSync runs Reconcile for day, then Sync for each day the call walked and did not skip; it reports
// whether Reconcile failed.
func (t *ticker) reconcileAndSync(ctx context.Context, day contracts.Day) (failed bool) {
	var cursor contracts.Day
	haveCursor := false
	if t.gaps != nil {
		cctx, cancel := context.WithTimeout(ctx, ledgerTimeout)
		cur, err := t.ops.Cursor(cctx)
		cancel()
		cursor, haveCursor = cur.Day, err == nil
	}
	rctx, cancel := context.WithTimeout(ctx, reconcileTimeout)
	var err error
	if d, ok := t.rec.(runner.DetachedReconciler); ok {
		err = d.ReconcileDetached(rctx, day, t.group.spawn) // a launch: the runs are the group's
	} else {
		err = t.rec.Reconcile(rctx, day)
	}
	cancel()
	if err != nil {
		t.log.Error("reconcile failed", slog.String("day", string(day)), slog.String("kind", errorKind(err)))
	}
	if t.gaps == nil {
		return err != nil
	}
	if haveCursor {
		for _, d := range t.daysToSync(ctx, cursor, day) {
			sctx, cancel := context.WithTimeout(ctx, syncTimeout)
			_ = t.gaps.Sync(sctx, d, t.disabledCopy())
			cancel()
		}
	}
	t.clearBack(ctx)
	t.tickHook(ctx)
	return err != nil
}

// TickHook is the optional side of a runner.GapSyncer that is called once at the end of every
// reconcile tick, after the Syncs of the walked days: also when the cursor is caught up, the day is no
// session or the cursor read failed.
type TickHook interface {
	AfterTick(ctx context.Context)
}

// tickHook calls the TickHook of the gap syncer, if it has one, under tickHookTimeout. A panic in it is
// logged and does not leave the tick.
func (t *ticker) tickHook(ctx context.Context) {
	h, ok := t.gaps.(TickHook)
	if !ok {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			t.log.Error("tick hook panicked")
		}
	}()
	hctx, cancel := context.WithTimeout(ctx, tickHookTimeout)
	defer cancel()
	h.AfterTick(hctx)
}

func (t *ticker) disabledCopy() map[string]string {
	c := make(map[string]string, len(t.disabled))
	maps.Copy(c, t.disabled)
	return c
}

// jobCalendars lists the distinct calendars of the jobs, in order: that of the window of each job
// (defaultCalendar when it names none); defaultCalendar alone when there is no job.
func (t *ticker) jobCalendars() []string {
	seen := map[string]bool{}
	var out []string
	for _, j := range t.jobs {
		id := defaultCalendar
		if w := runner.RulesOf(j).Window; w != nil && w.CalendarID != "" {
			id = w.CalendarID
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		out = append(out, defaultCalendar)
	}
	sort.Strings(out)
	return out
}

// probeKnown asks every calendar of the jobs, the window and the slot ones, but defaultCalendar for
// the session of today; the ones that answer are the known set.
func (t *ticker) probeKnown() map[string]bool {
	known := map[string]bool{}
	if t.cal == nil {
		return known
	}
	ids := t.jobCalendars()
	for _, s := range t.slots() {
		ids = append(ids, s.CalendarID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), ledgerTimeout)
	defer cancel()
	today := dayOf(t.clk.Now())
	for _, id := range ids {
		if id == defaultCalendar || id == "" || known[id] {
			continue
		}
		if _, err := t.cal.Session(ctx, id, today); err == nil {
			known[id] = true
		}
	}
	return known
}

// walked lists the session days a Reconcile of today walks: the days after the cursor through today
// that are a session of at least one calendar of the jobs, in order; with no cursor, today alone when
// it is a session of one. A calendar that fails ends its own list.
func (t *ticker) walked(ctx context.Context, cursor, today contracts.Day) []contracts.Day {
	cctx, cancel := context.WithTimeout(ctx, ledgerTimeout)
	defer cancel()
	set := map[contracts.Day]bool{}
	for _, id := range t.jobCalendars() {
		if cursor == "" {
			if s, err := t.cal.Session(cctx, id, today); err == nil && s.IsSession {
				set[today] = true
			}
			continue
		}
		from := cursor
		for from < today {
			s, err := t.cal.NextSession(cctx, id, from)
			if err != nil || s.Day > today {
				break
			}
			set[s.Day] = true
			from = s.Day
		}
	}
	var out []contracts.Day
	for d := range set {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

func dayOf(at time.Time) contracts.Day { return contracts.Day(at.UTC().Format(dayLayout)) }
