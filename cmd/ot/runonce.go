package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/accounts"
	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/compute/buypriceapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/jobs/computefigures"
	"github.com/andrewrong/optdesk/internal/jobs/optioncandidates"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sourceorder"
	"github.com/andrewrong/optdesk/internal/sources"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/dividend"
	"github.com/andrewrong/optdesk/internal/store/finding"
	"github.com/andrewrong/optdesk/internal/store/hoursnotice"
	"github.com/andrewrong/optdesk/internal/store/observation"
	"github.com/andrewrong/optdesk/internal/store/openquote"
	reconstore "github.com/andrewrong/optdesk/internal/store/recon"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/underlying"
	"github.com/andrewrong/optdesk/internal/store/valuation"
)

func init() { register("run-once", runOnce) }

// maxSocketPath is the length from which a Unix socket path is refused: sun_path holds 104 bytes on macOS.
const maxSocketPath = 104

// runOnceConfig is what run-once needs from $OT_HOME/.env and the home; its values are never printed.
type runOnceConfig struct {
	// catchUpPermanentEvery is how long the catch-up pass waits after a request that ended with a permanent error
	// (OT_CATCH_UP_PERMANENT_EVERY, default 72h, never below 1h).
	catchUpPermanentEvery time.Duration
	// scanParallel is the workers of the weekly full scan (OT_SCAN_PARALLEL, default 1, 1 to 4).
	scanParallel                                                             int
	runnerDSN, seriesDSN, optionEodDSN, quoteSnapshotDSN, masterDSN, fredKey string
	pagesDSN, readingsDSN, loaderDSN, calendarSocket                         string
	// eventsDSN and alphaKey belong to earnings_refresh alone: an empty one leaves that job out, never the run.
	eventsDSN, alphaKey string
	// candidateDSN belongs to option_candidates alone: an empty one leaves that job out, never the run.
	candidateDSN, accountDSN string
	// ledgerDSN belongs to option_ledger alone: an empty one leaves that job out, never the run.
	ledgerDSN string
	// barDSN belongs to bars_refresh, fx_refresh and the HV step: an empty one leaves only them out, never the run.
	barDSN string
	// openDSN belongs to the four option open jobs: an empty one leaves only them out, never the run.
	openDSN string
	// resolveDSN belongs to underlying_resolve alone: an empty one leaves only that job out, never the run.
	resolveDSN string
	// barsWired is true when the deps hold the constructors of bars_refresh and fx_refresh (newDeps always does).
	barsWired bool
	// jquantsKey is the J-Quants key; an empty one leaves only the JP source out (JP entries get unsupported rows).
	jquantsKey string
	// factDSN and secAgent belong to the fundamentals job and the valuation step of compute_figures: an empty one
	// leaves only them out, never the run.
	factDSN, secAgent string
	socketPath        string
	// scheduler is set by ot scheduler alone: the jobs it leaves out are recorded (not_wired.go).
	scheduler bool
	// reconDSN is the line of the recon writer; empty holds recon_bars.
	reconDSN string
	// dataCheckDSN is the line of the data check writer; empty holds data_check.
	dataCheckDSN string
}

func loadRunOnceConfig(a *app) (runOnceConfig, error) { return loadConfig(a, false) }

// loadConfig reads the lines of run-once from $OT_HOME/.env. With allowNoFredKey an empty FRED_API_KEY is not
// an error: ot scheduler then leaves fred_series out (Decision 8). A missing DSN is always an error.
// The catch-up setting of .env and its bounds.
const (
	envCatchUpPermanent      = "OT_CATCH_UP_PERMANENT_EVERY"
	defaultCatchUpPermanent  = 72 * time.Hour
	minCatchUpPermanentEvery = time.Hour
)

// catchUpPermanentOf parses catch_up_permanent_every: empty is the default, anything below one hour or not a
// duration is refused.
func catchUpPermanentOf(v string) (time.Duration, error) {
	if v == "" {
		return defaultCatchUpPermanent, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("catch_up_permanent_every (%s) is not a duration", envCatchUpPermanent)
	}
	if d < minCatchUpPermanentEvery {
		return 0, fmt.Errorf("catch_up_permanent_every (%s) must be at least %s", envCatchUpPermanent, minCatchUpPermanentEvery)
	}
	return d, nil
}

// The weekly scan setting of .env and its bounds.
const (
	envScanParallel     = "OT_SCAN_PARALLEL"
	defaultScanParallel = 1
	maxScanParallel     = 4
)

// scanParallelOf parses scan_parallel: empty is the default, anything outside 1 to 4 or not a number is refused.
func scanParallelOf(v string) (int, error) {
	if v == "" {
		return defaultScanParallel, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 0, fmt.Errorf("scan_parallel (%s) is not a number", envScanParallel)
	}
	if n < 1 || n > maxScanParallel {
		return 0, fmt.Errorf("scan_parallel (%s) must be from 1 to %d", envScanParallel, maxScanParallel)
	}
	return n, nil
}

func loadConfig(a *app, allowNoFredKey bool) (runOnceConfig, error) {
	env, err := a.envFile()
	if err != nil {
		return runOnceConfig{}, err
	}
	c := runOnceConfig{
		runnerDSN:        env[store.DSNEnvRunner],
		seriesDSN:        env[store.DSNEnvSeriesFred],
		optionEodDSN:     env[store.DSNEnvOptionEod],
		quoteSnapshotDSN: env[store.DSNEnvQuoteSnapshot],
		masterDSN:        env[store.DSNEnvMaster],
		fredKey:          env["FRED_API_KEY"],
		pagesDSN:         env[store.DSNEnvPages],
		readingsDSN:      env[store.DSNEnvReadings],
		loaderDSN:        env[store.DSNEnvLoader],
		calendarSocket:   env[envCalendarSocket],
		eventsDSN:        env[store.DSNEnvEvents],
		alphaKey:         env[envAlphaKey],
		jquantsKey:       env[envJQuantsKey],
		factDSN:          env[store.DSNEnvFundamental],
		secAgent:         env[envSECUserAgent],
		candidateDSN:     env[store.DSNEnvCandidate],
		accountDSN:       env[store.DSNEnvAccount],
		ledgerDSN:        env[store.DSNEnvOptionLedger],
		barDSN:           env[bar.DSNEnvBar],
		openDSN:          env[openquote.DSNEnvOptionOpen],
		resolveDSN:       env[underlying.DSNEnvResolve],
		reconDSN:         env[reconstore.DSNEnvRecon],
		dataCheckDSN:     env[finding.DSNEnvDataCheck],
		barsWired:        a.deps.openBar != nil && a.deps.newBarsRefresh != nil && a.deps.newFxRefresh != nil && a.deps.newHistory != nil,
	}
	for _, l := range []struct{ name, v string }{
		{store.DSNEnvRunner, c.runnerDSN}, {store.DSNEnvSeriesFred, c.seriesDSN},
		{store.DSNEnvOptionEod, c.optionEodDSN}, {store.DSNEnvQuoteSnapshot, c.quoteSnapshotDSN},
		{store.DSNEnvMaster, c.masterDSN}, {store.DSNEnvPages, c.pagesDSN},
		{store.DSNEnvReadings, c.readingsDSN}, {store.DSNEnvLoader, c.loaderDSN}, {"FRED_API_KEY", c.fredKey},
	} {
		if l.v == "" && (!allowNoFredKey || l.name != "FRED_API_KEY") {
			return runOnceConfig{}, fmt.Errorf("%s is missing in .env", l.name)
		}
	}
	// watch.toml is still checked here until issue 10 of docs/design/underlyings.md; no job follows it.
	if _, err = loadWatch(a); err != nil {
		return runOnceConfig{}, err
	}
	if c.catchUpPermanentEvery, err = catchUpPermanentOf(env[envCatchUpPermanent]); err != nil {
		return runOnceConfig{}, err
	}
	if c.scanParallel, err = scanParallelOf(env[envScanParallel]); err != nil {
		return runOnceConfig{}, err
	}
	c.socketPath = filepath.Join(a.getenv("OT_HOME"), "run", "ibkr.sock")
	if len(c.socketPath) >= maxSocketPath {
		return runOnceConfig{}, fmt.Errorf("socket path too long")
	}
	return c, nil
}

func runOnce(a *app, args []string) error {
	fs := flag.NewFlagSet("run-once", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dayFlag := fs.String("day", "", "day YYYY-MM-DD (default: today in "+marketZone+")")
	dryRun := fs.Bool("dry-run", false, "capture through the live broker into memory; no store, no guard, no write")
	force := fs.Bool("force", false, "post the requests with force (a stored day is run again); not read by --dry-run")
	var ef enqueueFlags
	ef.register(fs)
	var jobNames []string
	fs.Func("job", "a job id to enqueue (repeatable); with --dry-run: option_eod, option_eod_jp or quote_snapshot", func(v string) error {
		jobNames = append(jobNames, v)
		return nil
	})
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dryRun {
		for _, v := range jobNames {
			if !slices.Contains(dryRunJobs, v) {
				return fmt.Errorf("--job %q is not one of %s", v, strings.Join(dryRunJobs, ", "))
			}
		}
		return runDryRun(context.Background(), a, jobNames, *dayFlag)
	}
	if a.profile.Name == "demo" {
		return fmt.Errorf("run-once needs a real profile; the demo profile opens no store")
	}
	clk := a.deps.newClock()
	day, err := dayOrDefault(clk, *dayFlag)
	if err != nil {
		return err
	}
	return enqueue(context.Background(), a, "run-once", buildRequests(jobNames, day, clk.Now(), *force, true), ef)
}

// wiring is what run-once, backfill and ot scheduler build from the open stores.
type wiring struct {
	ledger store.OpsLedger
	cal    clock.Calendar
	jobs   []contracts.Job
	// brokerUp is false when the dial at start failed and the option jobs hold the stand-in broker.
	brokerUp bool
	// factory builds a job anew for the probe of ot scheduler; its stores stay open until use returns.
	factory jobFactory
	// off is the reason a job is left out, by id: the startOff of every family and the reason a build returned.
	off map[string]string
	// held is the jobs of jobs whose build returned a reason: they are left out of run-once and backfill; the
	// scheduler keeps them in jobs so that its ticker knows the schedule (preflight.go).
	held map[string]contracts.Job
	// dial dials the broker anew; the broker it returns is closed when withWiring returns.
	dial func(ctx context.Context) (broker.Broker, error)
	// rebuild builds the job of a family anew over a dialled broker, for the probe of a family that has no case.
	rebuild func(ctx context.Context, id string, brk broker.Broker) (contracts.Job, string, error)
	// bars holds bars_refresh and fx_refresh (empty for a deps without them); barsOff is the reason they are left out
	// of run-once and backfill, barsDSNOff the part of it that only a restart cures; dialHistory dials the history client anew.
	bars        []contracts.Job
	barsOff     string
	barsDSNOff  string
	dialHistory func(ctx context.Context) (broker.HistoryClient, error)
}

// runnable is jobs without the held jobs and the bars jobs that have a reason; each left-out job is logged by id
// and reason.
func (w wiring) runnable(log *slog.Logger) []contracts.Job {
	drop := map[contracts.Job]bool{}
	for _, j := range w.jobs {
		if _, ok := w.held[j.ID()]; ok && w.off[j.ID()] != "" {
			log.Warn("job left out", "component", "ot", "job", j.ID(), "status", w.off[j.ID()])
			drop[j] = true
		}
	}
	if w.barsOff != "" {
		for _, j := range w.bars {
			log.Warn("job left out", "component", "ot", "job", j.ID(), "status", w.barsOff)
			drop[j] = true
		}
	}
	if len(drop) == 0 {
		return w.jobs
	}
	out := make([]contracts.Job, 0, len(w.jobs))
	for _, j := range w.jobs {
		if !drop[j] {
			out = append(out, j)
		}
	}
	return out
}

// jobFactory builds the jobs over the stores withWiring opened.
type jobFactory struct {
	d deps
	// capture is non-nil for `ot sources check`: the bar store is then the in-memory one.
	capture *checkCapture
	clk     clock.Clock
	// cal is the session calendar of the run, set by wireJobs; bars_refresh gets it for its fallback.
	cal clock.Calendar
	// presence decides for bars_refresh whether a key has its bar of the day; nil leaves the job on its stored rows.
	presence barsrefresh.Presence
	src      sources.Source
	// order is the source order of the run (sources.go); the zero value is the default order.
	order sourceorder.Config
	ser   store.SeriesStore
	eod   store.OptionEodStore
	snap  store.QuoteSnapshotStore
	// quotes reads the stored quote snapshot with the pages role; the writer role of snap has no USAGE on schema rd.
	quotes store.QuoteSnapshotReader
	inst   store.InstrumentStore
	// market is the instance the factory builds a market job for (market_instances.go); zero for a job of no market.
	market shared.Market
	// compute holds the stores of compute_figures.
	compute computefigures.ComputeStores
	// calendarSocket is the socket of the pyside services (calendar, ref bars, ref earnings) that calendar_refresh,
	// recon_bars, the bars fallback and earnings_refresh dial.
	calendarSocket string
	log            *slog.Logger
	// book is the account book of $OT_HOME/accounts.toml (accounts.go); the held lists take their aliases from it.
	book accounts.Book
	// loader is the session-day store opened with the loader line; only calendar_refresh gets it.
	loader store.SessionDayStore
	// hours is the notice store of the two calendar_hours families, opened by the first of them (wire_calendar.go);
	// hoursTried is true once an open was tried, so the second family neither opens again nor retries a failure.
	hours      hoursnotice.Store
	hoursTried bool
	// events and earn are what earnings_refresh gets: its store and the sources of the markets other than JP;
	// jp builds the J-Quants source over the symbols of one Plan (nil without a key).
	events store.EarningsDateStore
	earn   map[string]sources.EarningsSource
	jp     func(symbols []string) (sources.EarningsSource, error)
	// list and held are what every family that follows names gets (wire_underlying.go): the stored underlying list
	// and the held names by row key.
	list underlying.Reader
	// valuation and buy are what the option families price their entries with (buyprice_wire.go); valuation is nil
	// without the pages line, which leaves hand prices only.
	valuation valuation.Reader
	buy       buypriceapi.Resolver
	// entryFix, when set, rewrites the entries of each Plan of option_eod_jp (it resolves con_ids).
	entryFix func([]jobs.WatchEntry) []jobs.WatchEntry
	// reasons is the reason writer of the ledger of the run (nil: the option_eod jobs write no reasons).
	reasons runview.ReasonWriter
	held    func(context.Context) (map[string]bool, error)
	// candidates, accounts and earnRd are what option_candidates (optioncandidates.New) gets besides the compute stores;
	// the last two may be nil.
	candidates store.CandidateWriter
	// shadow is the strategy and the results store beside the candidate store (strategy_wire.go); zero without the line.
	shadow   shadowStores
	accounts store.AccountReader
	// candAliases is the account labels of the gateways file, main first; a nil list reads no account.
	candAliases []string
	// candOpen reads the option_open snapshot for option_candidates; nil reads option_eod only.
	candOpen openquote.OptionOpenReader
	// candExcl reads the captures marked wrong for option_candidates; nil excludes nothing.
	candExcl openquote.CaptureExclusionReader
	// putDelta reads the owner's put_delta_max for the strategy screen of option_candidates; nil keeps the default.
	overrides optioncandidates.ParamOverridesFunc
	// settingsVer reads the settings version of a run, which the candidate jobs write on their rows; nil writes none.
	settingsVer optioncandidates.SettingsVersionFunc
	earnRd      store.EarningsDateReader
	// div is the dividend store of dividend_capture, opened with the events line.
	div dividend.Store
	// bars and hist are what bars_refresh and fx_refresh get: the bar store opened with the bar line and the history client.
	bars bar.BarStore
	hist broker.HistoryClient
	// facts is the fact store opened with the fundamental line (nil when the family left it out): the fundamentals
	// job writes it and the valuation step of compute_figures reads it.
	facts store.FactStore
	// obs is the raw observation store fred_series writes and sizes its windows by (wire_fred.go); nil without it.
	obs observation.Store
	// fd holds the constructors of the valuation step (zero when deps hold none).
	fd fundamentalsDeps
}

// withWiring opens the stores and the broker, wires fred_series, option_eod, quote_snapshot, compute_figures and calendar_refresh, then
// calls use; it closes what it opened on every path, last opened first. check runs after the ledger is
// open and before the other stores are opened; it may be nil. A failed dial does not stop the call: the
// option jobs get a broker that answers retryable. An empty FRED key (only ot scheduler lets it through)
// gives fred_series a source that answers permanent. No error text holds a DSN, a path or a key.
func withWiring(
	ctx context.Context, a *app, clk clock.Clock, cfg runOnceConfig, check func(store.OpsLedger) error, use func(wiring) error,
) error {
	d := a.deps
	if d.openLedger != nil {
		d.openLedger = a.withStatementAliases(d.openLedger)
	}
	sd, loader, closeDays, err := openSessionDays(ctx, d, cfg)
	if err != nil {
		return err
	}
	defer closeDays()
	ledger, closeLedger, err := openLedgerWithReasons(ctx, d, cfg.runnerDSN)
	if err != nil {
		return err
	}
	defer closeLedger()
	if check != nil {
		if err := check(ledger); err != nil {
			return err
		}
	}
	ser, err := d.openSeries(ctx, cfg.seriesDSN)
	if err != nil {
		return causefDSN(err, cfg.seriesDSN, "open series store with %s failed", store.DSNEnvSeriesFred)
	}
	defer func() { _ = ser.Close() }()
	eod, err := d.openOptionEod(ctx, cfg.optionEodDSN)
	if err != nil {
		return causefDSN(err, cfg.optionEodDSN, "open option_eod store with %s failed", store.DSNEnvOptionEod)
	}
	defer func() { _ = eod.Close() }()
	snap, quotes, closeSnap, err := openQuoteSnapshots(ctx, d, cfg)
	if err != nil {
		return err
	}
	defer closeSnap()
	instr, err := d.openInstrument(ctx, cfg.masterDSN)
	if err != nil {
		return causefDSN(err, cfg.masterDSN, "open instrument store with %s failed", store.DSNEnvMaster)
	}
	defer func() { _ = instr.Close() }()
	cs, closeCompute, err := openComputeStores(ctx, a.log, d, cfg, sd)
	if err != nil {
		return err
	}
	defer closeCompute()
	src, err := fredSource(d, cfg, clk)
	if err != nil {
		return err
	}
	events, earn, jp, closeEvents, err := openEarnings(ctx, a, d, cfg)
	if err != nil {
		return err
	}
	defer closeEvents()
	brk, brokerUp := dialOrStandIn(ctx, a, cfg.socketPath)
	defer func() { _ = brk.Close() }()
	var extra closerSet
	defer extra.closeAll()
	return wireJobs(ctx, a, cfg, use, brk, brokerUp, &extra, d.newCalendar(sd),
		jobFactory{d: d, capture: a.capture, clk: clk, src: src, ser: a.capture.seriesStore(ser),
			eod: eod, snap: snap, quotes: quotes, inst: a.capture.instruments(instr),
			compute: withMarks(withInstruments(cs, instr), ledger), loader: loader,
			calendarSocket: cfg.calendarSocketPath(), log: a.log,
			events: events, earn: earn, jp: jp}, ledger)
}

// wireJobs builds the jobs over the open stores, one family after the other by order (jobreg.go), and calls use. A
// family left out answers nil; a held one answers its reason, kept in wiring.held and wiring.off.
func wireJobs(
	ctx context.Context, a *app, cfg runOnceConfig, use func(wiring) error, brk broker.Broker, brokerUp bool,
	extra *closerSet, cal clock.Calendar, f jobFactory, ledger store.OpsLedger,
) error {
	book, err := a.loadBook()
	if err != nil {
		return err
	}
	f.book = book
	if f.order, err = a.loadSourceOrder(); err != nil {
		return err
	}
	f.cal = cal
	wireHeldCalls(cfg, &f, extra, a.log)
	if err := openJobList(ctx, a, cfg, &f, extra); err != nil {
		return err
	}
	rw, _ := ledger.(runview.ReasonWriter) // nil: the families that write reasons answer an error naming the job
	f.reasons = rw
	jc := newJobCtx(cfg, &f, brk, brokerUp, cal, extra, rw)
	w := wiring{ledger: ledger, cal: cal, brokerUp: brokerUp, off: startDisabled(cfg, brokerUp), held: map[string]contracts.Job{}}
	steps := slices.Clone(jobSteps)
	runSteps := func(below int) error {
		for len(steps) > 0 && (below < 0 || steps[0].after < below) {
			js, err := steps[0].run(ctx, a, jc, &w)
			if err != nil {
				return err
			}
			w.jobs = append(w.jobs, js...)
			steps = steps[1:]
		}
		return nil
	}
	for _, fam := range sortedJobFamilies() {
		if err := runSteps(fam.order); err != nil {
			return err
		}
		j, reason, err := fam.build(ctx, a, jc)
		if err != nil {
			return err
		}
		if j == nil {
			continue
		}
		w.jobs = append(w.jobs, j)
		if reason != "" {
			w.held[fam.id], w.off[fam.id] = j, reason
		}
	}
	if err := runSteps(-1); err != nil {
		return err
	}
	if err := jc.notWired.flush(ctx); err != nil {
		a.log.Warn("not wired set not stored", "component", "ot", "status", "failed")
	}
	if cal != nil {
		if err := checkSlotWindows(ctx, cal, w.jobs, a.deps.newClock().Now()); err != nil {
			return fmt.Errorf("assemble jobs: %w", err)
		}
	}
	if err := checkJobRules(w.jobs); err != nil {
		return fmt.Errorf("assemble jobs: %w", err)
	}
	w.factory = f
	w.rebuild = rebuilder(a, *jc, f)
	w.barsDSNOff = cfg.barsOff()
	w.dial, w.dialHistory = redialers(a, cfg, extra)
	return use(w)
}

// closerSet holds the brokers, readers and stores opened after start, so that withWiring closes them.
type closerSet struct {
	mu sync.Mutex
	cs []io.Closer
}

func (s *closerSet) add(b broker.Broker) { s.addCloser(b) }

// addCloser holds anything else withWiring opens after start (the account readers and store).
func (s *closerSet) addCloser(c io.Closer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cs = append(s.cs, c)
}

// Close closes what the set holds, so that one set can hold another.
func (s *closerSet) Close() error {
	s.closeAll()
	return nil
}

func (s *closerSet) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.cs {
		_ = b.Close()
	}
}

// dialOrStandIn dials the broker once; a failure is logged by step name only and gives the stand-in
// broker, whose Close does nothing. The bool is false for the stand-in.
func dialOrStandIn(ctx context.Context, a *app, socketPath string) (broker.Broker, bool) {
	b, err := a.deps.dialBroker(ctx, socketPath, broker.Options{})
	if err != nil {
		a.log.Error("dial broker failed: the option jobs answer retryable", "component", "ot", "step", "dial broker")
		return unreachableBroker{}, false
	}
	return b, true
}

// openSessionDays opens the window store with the runner line and the store of calendar_refresh with the loader
// line; the returned func closes both, the loader store first.
func openSessionDays(ctx context.Context, d deps, cfg runOnceConfig) (sd, loader store.SessionDayStore, closeAll func(), err error) {
	sd, err = d.openSessionDay(ctx, cfg.runnerDSN)
	if err != nil {
		return nil, nil, nil, causefDSN(err, cfg.runnerDSN, "open session-day store with %s failed", store.DSNEnvRunner)
	}
	loader, err = d.openSessionDay(ctx, cfg.loaderDSN)
	if err != nil {
		_ = sd.Close()
		return nil, nil, nil, causefDSN(err, cfg.loaderDSN, "open session-day store with %s failed", store.DSNEnvLoader)
	}
	return sd, loader, func() { _ = loader.Close(); _ = sd.Close() }, nil
}

// openComputeStores opens the stores compute_figures reads and writes: catalog, eod, terms, names and series
// with the pages line, the readings store with the readings line; the session days are the runner store
// already open. The index-id reader is opened with the pages line when d.openIndexIDs is set; with none, or when
// it fails, IndexIDs stays nil with one warning and the rv20 keys fail. The returned func closes what was opened, last opened first.
func openComputeStores(
	ctx context.Context, log *slog.Logger, d deps, cfg runOnceConfig, sd store.SessionDayStore,
) (computefigures.ComputeStores, func(), error) {
	var closers []func() error
	closeAll := func() {
		for _, closer := range slices.Backward(closers) {
			_ = closer()
		}
	}
	pagesFail := func(err error) error {
		return causefDSN(err, cfg.pagesDSN, "open compute stores with %s failed", store.DSNEnvPages)
	}
	cs := computefigures.ComputeStores{SessionDays: sd}
	cat, err := d.openOptionCatalog(ctx, cfg.pagesDSN)
	if err != nil {
		return computefigures.ComputeStores{}, nil, pagesFail(err)
	}
	closers = append(closers, cat.Close)
	cs.Catalog = cat
	eod, err := d.openOptionEod(ctx, cfg.pagesDSN)
	if err != nil {
		closeAll()
		return computefigures.ComputeStores{}, nil, pagesFail(err)
	}
	closers = append(closers, eod.Close)
	cs.OptionEod = eod
	terms, err := d.openOptionTerms(ctx, cfg.pagesDSN)
	if err != nil {
		closeAll()
		return computefigures.ComputeStores{}, nil, pagesFail(err)
	}
	closers = append(closers, terms.Close)
	cs.Terms = terms
	names, err := d.openInstrumentName(ctx, cfg.pagesDSN)
	if err != nil {
		closeAll()
		return computefigures.ComputeStores{}, nil, pagesFail(err)
	}
	closers = append(closers, names.Close)
	cs.Names = names
	ser, err := d.openSeries(ctx, cfg.pagesDSN)
	if err != nil {
		closeAll()
		return computefigures.ComputeStores{}, nil, pagesFail(err)
	}
	closers = append(closers, ser.Close)
	cs.Series = ser
	if d.openIndexIDs == nil {
		log.Warn("index id reader left out", "component", "ot", "step", "market.rv20", "status", "no index id opener")
	} else if ids, err := d.openIndexIDs(ctx, cfg.pagesDSN); err != nil {
		log.Warn("index id reader left out", "component", "ot", "step", "market.rv20", "status", "open failed", "err", causeText(err))
	} else {
		closers = append(closers, ids.Close)
		cs.IndexIDs = ids
	}
	rd, err := d.openReading(ctx, cfg.readingsDSN)
	if err != nil {
		closeAll()
		return computefigures.ComputeStores{}, nil, causefDSN(err, cfg.readingsDSN, "open readings store with %s failed", store.DSNEnvReadings)
	}
	closers = append(closers, rd.Close)
	cs.Readings = rd
	return cs, closeAll, nil
}

// openEarnings opens the earnings store with the events line (the stand-in when the line is empty) and builds the
// Alpha Vantage source (none when the key is empty) and the maker of the J-Quants source, which the job calls at each
// Plan over the JP names of that Plan (nil, with one logged line naming the key, when its key is empty). The returned
// func closes the store. No error holds a DSN or a key.
func openEarnings(ctx context.Context, a *app, d deps, cfg runOnceConfig) (
	store.EarningsDateStore, map[string]sources.EarningsSource, func([]string) (sources.EarningsSource, error), func(), error,
) {
	var events store.EarningsDateStore = noEventsStore{}
	if cfg.eventsDSN != "" {
		var err error
		events, err = d.openEarningsDates(ctx, cfg.eventsDSN)
		if err != nil {
			return nil, nil, nil, nil, causefDSN(err, cfg.eventsDSN, "open earnings store with %s failed", store.DSNEnvEvents)
		}
	}
	earn := map[string]sources.EarningsSource{}
	if cfg.alphaKey != "" {
		av, err := d.newAlphaVantage(sources.EarningsConfig{BaseURL: alphaVantageBaseURL, APIKey: cfg.alphaKey})
		if err != nil {
			_ = events.Close()
			return nil, nil, nil, nil, fmt.Errorf("build Alpha Vantage source failed: %w", err)
		}
		earn["US"] = av
	}
	var jp func([]string) (sources.EarningsSource, error)
	if cfg.jquantsKey == "" {
		a.log.Warn("JP earnings source left out", "component", "ot", "status", reasonNoJQuantsKey)
	} else {
		jp = func(symbols []string) (sources.EarningsSource, error) {
			jq, err := d.newJQuants(sources.EarningsConfig{BaseURL: jquantsBaseURL, APIKey: cfg.jquantsKey, Symbols: symbols})
			if err != nil {
				return nil, fmt.Errorf("build J-Quants source failed: %w", err)
			}
			return jq, nil
		}
	}
	return events, earn, jp, func() { _ = events.Close() }, nil
}

// openQuoteSnapshots opens the quote snapshot store of the writer role and the one of the pages role that reads it
// (the writer role has no USAGE on schema rd); closeSnap closes both.
func openQuoteSnapshots(
	ctx context.Context, d deps, cfg runOnceConfig,
) (snap store.QuoteSnapshotStore, quotes store.QuoteSnapshotReader, closeSnap func(), err error) {
	snap, err = d.openQuoteSnapshot(ctx, cfg.quoteSnapshotDSN)
	if err != nil {
		return nil, nil, nil, causefDSN(err, cfg.quoteSnapshotDSN, "open quote_snapshot store with %s failed", store.DSNEnvQuoteSnapshot)
	}
	rd, err := d.openQuoteSnapshot(ctx, cfg.pagesDSN)
	if err != nil {
		_ = snap.Close()
		return nil, nil, nil, causefDSN(err, cfg.pagesDSN, "open quote_snapshot store with %s failed", store.DSNEnvPages)
	}
	return snap, rd, func() { _ = rd.Close(); _ = snap.Close() }, nil
}

// withInstruments gives the stores of compute_figures the instrument reader, which the instance of a market uses to
// place an underlying in its market.
func withInstruments(cs computefigures.ComputeStores, in store.InstrumentReader) computefigures.ComputeStores {
	if in != nil {
		cs.Instruments = in
	}
	return cs
}

// withMarks gives the stores of compute_figures the ledger's marks, which tell an input that is confirmed absent
// from one still to come.
func withMarks(cs computefigures.ComputeStores, ledger store.OpsLedger) computefigures.ComputeStores {
	cs.Marks = ledger
	return cs
}
