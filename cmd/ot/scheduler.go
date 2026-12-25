package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"syscall"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/runner/sched"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/jobrun"
	"github.com/andrewrong/optdesk/internal/store/jobrunpg"
	"github.com/jonboulle/clockwork"
)

func init() { register("scheduler", schedulerCmd) }

const (
	// exitReplaced is the exit code of ot scheduler after a drain because another build replaced it; a
	// supervisor restarts it.
	exitReplaced = 75

	healthPortEnv     = "OT_SCHED_HEALTH_PORT"
	defaultHealthPort = 8765
	healthHost        = "127.0.0.1"
	healthStaleAfter  = 60 * time.Second

	lockWait  = 60 * time.Second // how long a second ot scheduler retries the lock
	lockEvery = 5 * time.Second
)

// stopOnSignal is deps.notifyContext: the context ends on interrupt or SIGTERM.
func stopOnSignal(ctx context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
}

// schedulerCmd is `ot scheduler`: the one resident process that owns the instance fence and runs the ticker.
// It returns an error for every way out but a drain; exitError carries the code, so no os exit happens here
// and every deferred close runs.
func schedulerCmd(a *app, args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "status":
			return schedStatusCmd(a, args[1:])
		case "can-restart":
			return schedCanRestartCmd(a, args[1:])
		case "busy":
			return schedBusyCmd(a, args[1:])
		}
		return fmt.Errorf("usage: ot scheduler")
	}
	if a.profile.Name == "demo" {
		return fmt.Errorf("scheduler needs a real profile; the demo profile opens no store")
	}
	cfg, err := loadConfig(a, true)
	if err != nil {
		return err
	}
	sender, err := telegramSender(a)
	if err != nil {
		return err
	}
	alertsDSN, err := alertsDSN(a)
	if err != nil {
		return err
	}
	rules, err := loadAlertRules(a, "")
	if err != nil {
		return err
	}
	ln, err := listenHealth(a.getenv)
	if err != nil {
		return err
	}
	defer func() { _ = ln.Close() }()
	ctx, stop := a.deps.notifyContext(context.Background())
	defer stop()
	fw := a.deps.newFwClock()
	inst, fence, err := lockFence(ctx, a, fw, cfg)
	if err != nil {
		return err
	}
	cfg.scheduler = true // the one place a job left out is recorded as not_wired
	health := &healthGate{ln: ln, clk: fw}
	defer health.close()
	p := &schedProcess{exe: &exeIdentity{read: execIdentity}, a: a, fw: fw, cfg: cfg, health: health, sender: sender, alertsDSN: alertsDSN, rules: rules}
	err = p.run(ctx, inst, fence)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sched.ErrExecutableChanged):
		return &exitError{code: exitReplaced, err: errors.New("scheduler stopped: another build replaced it")}
	case errors.Is(err, sched.ErrLoopFrozen):
		return errors.New("scheduler stopped: the loop froze")
	}
	return err
}

// reasonCrashed is the reason of a run the start of the scheduler closes: the one the lapsed-lease path writes.
const reasonCrashed = "crashed"

// reasonOrderedStop is the reason of a run the start closes when the previous process was of another build: a
// restart by a deploy is no strike (docs/design/restart-resume.md Decision 4). The runner writes the same text.
const reasonOrderedStop = "ordered_stop"

// closeRunningAtStart closes every running row the previous process left (docs/design/single-runner.md Decisions 4
// and 5). It runs with the fence held and before the ticker is built; an error stops the start. No error text holds
// a DSN. The reason is ordered_stop when the previous process recorded another build, crashed otherwise.
func closeRunningAtStart(ctx context.Context, a *app, clk clockwork.Clock, ledger store.OpsLedger, dsn string) error {
	return closeRunning(ctx, a, clk, ledger, func() string { return closeReason(ctx, a, dsn) })
}

// closeRunning is closeRunningAtStart with the reason given by why, asked once the ledger is known to close.
func closeRunning(ctx context.Context, a *app, clk clockwork.Clock, ledger store.OpsLedger, why func() string) error {
	rc, ok := ledger.(store.RunCloser)
	if !ok {
		return errors.New("the ledger cannot close running runs: scheduler not started")
	}
	reason := why()
	n, err := rc.CloseRunning(ctx, clk.Now(), reason)
	if err != nil {
		return errors.New("close running runs at start failed: scheduler not started")
	}
	a.log.Info("closed running runs left by the previous process", "component", "ot", "status", reason, "rows", n)
	return nil
}

// closeReason reads the build of the previous process before this one records its own. An empty, an equal or an
// unreadable build gives crashed; a read error is logged and does not stop the start.
func closeReason(ctx context.Context, a *app, dsn string) string {
	sl, err := a.deps.openSchedulerLedger(ctx, dsn)
	if err != nil {
		a.log.Warn("read the previous build failed: closing running runs as crashed", "component", "ot", "stage", "open")
		return reasonCrashed
	}
	defer func() { _ = sl.Close() }()
	st, err := sl.Status(ctx)
	if err != nil {
		a.log.Warn("read the previous build failed: closing running runs as crashed", "component", "ot", "stage", "status")
		return reasonCrashed
	}
	if st.Build != "" && st.Build != buildIDOf(version) {
		return reasonOrderedStop
	}
	return reasonCrashed
}

// lockFence takes the instance fence before anything else is opened. It retries every lockEvery of the clock
// for lockWait while another scheduler holds it. No error text holds a DSN.
func lockFence(ctx context.Context, a *app, clk clockwork.Clock, cfg runOnceConfig) (store.InstanceFence, store.Fence, error) {
	inst, err := a.deps.openFence(ctx, cfg.runnerDSN)
	if err != nil {
		return nil, nil, causefDSN(err, cfg.runnerDSN, "open instance fence with %s failed", store.DSNEnvRunner)
	}
	start := clk.Now()
	for {
		fence, err := inst.TryLock(ctx, buildIDOf(version))
		if err == nil {
			return inst, fence, nil
		}
		if clk.Since(start) >= lockWait {
			return nil, nil, fmt.Errorf("the scheduler lock is held or cannot be taken after %s: is another ot scheduler running?", lockWait)
		}
		t := clk.NewTimer(lockEvery)
		select {
		case <-ctx.Done():
			t.Stop()
			return nil, nil, errors.New("scheduler stopped before it took the lock")
		case <-t.Chan():
		}
	}
}

// runScheduler builds the scheduler over the open stores and runs it until it stops. ctx is the one of the
// session and ends on a lost fence; runCtx is the one of the process, which the ticker gets.
//
//nolint:funlen // one flat sequence of opens and builds, each with its fail line; splitting it would hide the close order
func runScheduler(ctx, runCtx context.Context, proc *schedProcess, fence store.Fence, w wiring, running func(runner.Scheduler) error) error {
	a, fw, cfg, sender, alertsDSN, rules := proc.a, proc.fw, proc.cfg, proc.sender, proc.alertsDSN, proc.rules
	d := a.deps
	sl, err := d.openSchedulerLedger(ctx, cfg.runnerDSN)
	if err != nil {
		return causefDSN(err, cfg.runnerDSN, "open scheduler ledger with %s failed", store.DSNEnvRunner)
	}
	defer func() { _ = sl.Close() }()
	if err := sl.SetState(ctx, buildIDOf(version)); err != nil {
		return errors.New("record the build in ops.scheduler_state failed")
	}
	disabled := schedulerDisabled(cfg, w)
	enabled := logLeftOut(a.log, w.jobs, disabled)
	kr := d.newKeyRunner(w.ledger, sl, fw)
	withGatewayOutage(ctx, a, cfg.pagesDSN, kr)
	syncers := gapSyncersOf(d)
	host, closeConsole := openConsoleHost(ctx, a, cfg.runnerDSN, cfg.pagesDSN, syncers.Keys, w.ledger, sl, fw)
	defer closeConsole()
	locks := shared.NewJobLocks() // one set for every build, so a swap keeps the locks of a run in flight
	giveHostLocks(host, locks)
	if host != nil {
		host.setSchedule(w.jobs, w.cal) // the catch-up pass asks for no day a job has not started yet
	}
	defer openRecapture(ctx, a, host, w.cal, cfg.pagesDSN)()
	runs, closeRuns := startJobRuns(ctx, a, cfg.runnerDSN, fw) // the ledger of job runs, built once beside the lock set
	defer closeRuns()
	obs, closeObs := startGapSource(ctx, a, cfg.runnerDSN) // the store the gaps are read from, beside the ledger of runs
	defer closeObs()
	cs := append(fredOnlyContracts(), startContractPass(ctx, a, host, obs, sl, w.cal, cfg.catchUpPermanentEvery, cfg.scanParallel)...)
	defer startFillPass(ctx, a, host, w.cal, cfg.runnerDSN)()              // the bars and rates are filled from their progress
	gate, closeWork := startWorkLedger(ctx, a, host, w.cal, cfg.runnerDSN) // fred_series and iv_history run by the ledger
	defer closeWork()
	withRuns, giveGaps := withJobLocksAndRuns(runs), withGaps(obs, cs, kr)
	build := newBuild(d.newReconciler, func(r runner.Reconciler, bf runner.Backfiller, l runner.JobLocks) {
		withRuns(r, bf, l)
		giveGaps(r, bf)
	}, locks, w.ledger, sl, w.cal, fw, kr, func(jobs []contracts.Job, bf runner.Backfiller) {
		if host == nil {
			return
		}
		fb, _ := bf.(runner.ForceBackfiller)
		if fb == nil {
			consoleOff(a, "the backfiller cannot force", nil)
		}
		host.set(jobs, fb)
	})
	p := &prober{w: w, log: a.log, hasKey: cfg.fredKey != ""}
	gated := func(jobs []contracts.Job) runner.Reconciler { return build(gate(jobs)) }
	swap := newSwapReconciler(enabled, gated, candidateProbe(w, p.probe), a.log)
	rec := &consoleReconciler{sw: swap, host: host}
	nf, err := newNotifier(a, ledgerGaps{sl}, sender, fw, true)
	if err != nil {
		return err
	}
	sent, err := openSent(ctx, a, alertsDSN)
	if err != nil {
		return err
	}
	defer func() { _ = sent.Close() }()
	an, closeAlerts, err := newAlertNotifier(ctx, a, sent, cfg.readingsDSN, rules, sender, fw, true)
	if err != nil {
		return err
	}
	defer closeAlerts()
	mn, closeMorning, err := newMorningNotifier(ctx, a, cfg.pagesDSN, sent, sender, fw, true)
	if err != nil {
		return err
	}
	defer closeMorning()
	farm := &farmGate{}
	fa := newFaultAlerter(w.jobs, sent, sender, a.log)
	fa.farm = farm
	syncers.SetFaultAlerter(fa)
	slow := newSlowNotifier(a, runs, sender, fw, true)
	syncers.SetReader(gapReaderOf(obs, cs))
	syn := syncers.Full(w.ledger, sl, fw)
	gaps := notifyingGaps{inner: syn, n: nf, alerts: an, morn: mn, slow: slow, log: a.log}
	gw, err := openGatewayWriter(ctx, cfg.runnerDSN)
	if err != nil {
		a.log.Warn("gateway state writer not opened", "component", "ot", "status", "failed", "class", errorClass(err), "err", causeText(err))
		gw = nil
	} else {
		defer func() { _ = gw.Close() }()
	}
	gaps.gateways = newGatewayPass(a, sent, sender, fw, gw)
	if gp, ok := gaps.gateways.(*gatewayPass); ok {
		gp.farm = farm
	}
	wireReconnect(gaps.gateways, host)
	if host != nil {
		sctx, cancel := clockTimeout(ctx, fw, startPhase)
		if err := host.Start(sctx); err != nil {
			consoleOff(a, "start failed", err)
		}
		cancel()
	}
	defer startGatewayLoop(ctx, fw, gaps)() // after the host has started: a pass may request jobs through it
	s := d.newScheduler(fence, sl, w.ledger, w.cal, fw, rec, gaps, w.jobs, disabled, proc.exe.forTicker())

	sched.WithPausedReason(s, reasonBrokerDown)

	if err := running(s); err != nil {
		return err
	}
	a.log.Info("scheduler running", "component", "ot", "status", "ok")
	err = s.Run(runCtx)
	switch {
	case err == nil, errors.Is(err, sched.ErrExecutableChanged), errors.Is(err, sched.ErrFenceLost), errors.Is(err, sched.ErrLoopFrozen):
		return err
	}
	return errors.New("scheduler stopped with an error; its text is withheld because it may hold a DSN or a key")
}

// jobRunStore is the store of ops.job_run: the ledger of the runner and the reader of the pages and the notice.
type jobRunStore interface {
	jobrun.JobRunLedger
	jobrun.JobRunReader
	// Release closes the pool; Close is the ledger's end of a run.
	Release() error
}

// openJobRunFunc opens the job-run store with a DSN.
type openJobRunFunc func(ctx context.Context, dsn string) (jobRunStore, error)

// openJobRunStore is the real opener (jobrunpg.Open).
func openJobRunStore(ctx context.Context, dsn string) (jobRunStore, error) {
	s, err := jobrunpg.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// startJobRuns opens the job-run store with the runner line and closes every row the previous process left open
// as "cut" (CloseOpen). The row records and is not a guard: without an opener, or when the open or the close
// fails, it logs one line without error text (it may hold a DSN) and returns nil, and the scheduler goes on
// without the ledger. The returned func releases the store.
func startJobRuns(ctx context.Context, a *app, dsn string, clk clockwork.Clock) (jobRunStore, func()) {
	if a.deps.openJobRun == nil {
		return nil, func() {}
	}
	st, err := a.deps.openJobRun(ctx, dsn)
	if err != nil {
		a.log.Warn("job run ledger not opened", "component", "ot", "status", "failed", "err", causeText(err))
		return nil, func() {}
	}
	release := func() { _ = st.Release() }
	n, err := st.CloseOpen(ctx, clk.Now())
	if err != nil {
		a.log.Warn("close open job runs at start failed", "component", "ot", "status", "failed")
		return st, release
	}
	a.log.Info("closed job runs left open by the previous process", "component", "ot", "status", "cut", "rows", n)
	return st, release
}

// withJobLocksAndRuns is withJobLocks that also gives the ledger to the reconciler and backfiller; a nil store
// gives none.
func withJobLocksAndRuns(st jobrun.JobRunLedger) func(runner.Reconciler, runner.Backfiller, runner.JobLocks) {
	return func(r runner.Reconciler, bf runner.Backfiller, locks runner.JobLocks) {
		withJobLocks(r, bf, locks)
		if st != nil {
			reconcile.WithJobRunLedger(r, st)
			reconcile.WithJobRunLedger(bf, st)
		}
	}
}

// withJobLocks gives the lock set to a reconciler and its backfiller (reconcile.WithJobLocks).
func withJobLocks(r runner.Reconciler, bf runner.Backfiller, locks runner.JobLocks) {
	reconcile.WithJobLocks(r, locks)
	reconcile.WithJobLocks(bf, locks)
}

// newBuild makes the build func of the swap reconciler: each call makes a new reconciler and backfiller,
// gives both the one lock set, and hands the job set and backfiller to built (nil: none). The set is made
// once by the caller, so a run that started before a swap still holds its job
// (docs/design/console-run-lock.md Decision 2).
func newBuild(
	newRec runner.NewReconcilerFunc, withLocks func(runner.Reconciler, runner.Backfiller, runner.JobLocks), locks runner.JobLocks,
	ops store.OpsLedger, sl store.SchedulerLedger, cal clock.Calendar, clk clockwork.Clock, kr runner.KeyRunner,
	built func([]contracts.Job, runner.Backfiller),
) func([]contracts.Job) runner.Reconciler {
	return func(jobs []contracts.Job) runner.Reconciler {
		rec, bf := newRec(ops, sl, cal, clk, jobs, runner.WindowRule{}, kr)
		withLocks(rec, bf, locks)
		if built != nil {
			built(jobs, bf)
		}
		return rec
	}
}

// consoleOff turns the job console down with one warn line; the scheduler goes on. The line carries the
// redacted text of cause (nil: none), since the raw text may hold a DSN.
func consoleOff(a *app, why string, cause error) {
	args := []any{"component", "ot", "status", "console off"}
	if cause != nil {
		args = append(args, "err", causeText(cause))
	}
	a.log.Warn("job console unavailable: "+why, args...)
}

// execIdentity is the runner.ExecIdentityFunc: size, mtime and inode of the running executable as one string.
func execIdentity() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", errors.New("cannot find the executable")
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return "", errors.New("cannot stat the executable")
	}
	var ino uint64
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		ino = uint64(st.Ino) //nolint:unconvert // the type of Ino differs between platforms
	}
	return fmt.Sprintf("%d-%d-%d", fi.Size(), fi.ModTime().UnixNano(), ino), nil
}

// healthAddr is the address of GET /health: the loopback address (not the name localhost) at the port of
// OT_SCHED_HEALTH_PORT, or the default.
func healthAddr(getenv func(string) string) (string, error) {
	port := defaultHealthPort
	if v := getenv(healthPortEnv); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > 65535 {
			return "", fmt.Errorf("%s is not a port number", healthPortEnv)
		}
		port = n
	}
	return net.JoinHostPort(healthHost, strconv.Itoa(port)), nil
}

func listenHealth(getenv func(string) string) (net.Listener, error) {
	addr, err := healthAddr(getenv)
	if err != nil {
		return nil, err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("scheduler: cannot listen on the health address %s", addr)
	}
	return ln, nil
}

// healthHandler answers GET /health: 200 while the fence is held and the last tick is under 60 seconds old
// on clk, else 503. It reads the scheduler and nothing else.
func healthHandler(s runner.Scheduler, clk clockwork.Clock) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/health":
			http.NotFound(w, r)
		case r.Method != http.MethodGet:
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		case s.FenceHeld() && clk.Since(s.LastTick()) < healthStaleAfter:
			_, _ = w.Write([]byte("ok\n"))
		default:
			http.Error(w, "unhealthy", http.StatusServiceUnavailable)
		}
	})
}

// candidateProbe is the probe of the prober with option_candidates added: the line of .env is read once at
// start, so a missing one keeps the job out until the process restarts, as for earnings_refresh.
func candidateProbe(w wiring, next func(context.Context, string) (contracts.Job, string)) func(context.Context, string) (contracts.Job, string) {
	return func(ctx context.Context, id string) (contracts.Job, string) {
		if id != jobOptionCandidates {
			return next(ctx, id)
		}
		if r := w.off[jobOptionCandidates]; r != "" {
			return nil, r
		}
		j, err := w.factory.optionCandidates()
		if err != nil {
			logBuildFailed(w.factory.log, id, err)
			return nil, reasonBuildJob
		}
		return j, ""
	}
}

// logLeftOut logs one "job left out" warning with job and reason for every entry of disabled, in sorted order,
// whether or not the job was built, so a job that was never built still shows why it is held. The reason goes
// under "status": the log whitelist drops a "reason" key. It returns the jobs of jobs that are not in disabled.
func logLeftOut(log *slog.Logger, jobs []contracts.Job, disabled map[string]string) []contracts.Job {
	ids := make([]string, 0, len(disabled))
	for id := range disabled {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		log.Warn("job left out", "component", "ot", "job", id, "status", disabled[id])
	}
	var enabled []contracts.Job
	for _, j := range jobs {
		if _, off := disabled[j.ID()]; !off {
			enabled = append(enabled, j)
		}
	}
	return enabled
}

// schedulerDisabled is startDisabled plus, for each held job, its reason when startDisabled lacks it.
func schedulerDisabled(cfg runOnceConfig, w wiring) map[string]string {
	out := startDisabled(cfg, w.brokerUp)
	for id := range w.held {
		if _, ok := out[id]; !ok && w.off[id] != "" {
			out[id] = w.off[id]
		}
	}
	return out
}

// giveHostLocks hands the console host the lock set the builds share; a nil host (console off) or set is ignored.
func giveHostLocks(host *consoleHost, locks runner.JobLocks) {
	if host == nil || locks == nil {
		return
	}
	host.setLocks(locks)
}
