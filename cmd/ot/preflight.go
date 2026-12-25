package main

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/optioneod"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/jobs/spotrefresh"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/sources"
)

// The job ids of the jobs ot wires by name, and the reasons a job is left out (Decision 8 of
// docs/design/scheduler.md). A reason holds no key and no path.
const (
	jobFredSeries      = "fred_series"
	jobOptionEod       = "option_eod"
	jobOptionEodJP     = "option_eod_jp"
	jobQuoteSnapshot   = "quote_snapshot"
	jobEarningsRefresh = "earnings_refresh"
	jobBarsRefresh     = "bars_refresh"
	jobFxRefresh       = "fx_refresh"
	jobFxIntraday      = "fx_intraday"

	calendarXTKS = instrumentclass.CalendarJP

	reasonNoFredKey  = "FRED_API_KEY is not set"
	reasonBrokerDown = "broker is not reachable"
	reasonBuildJob   = "the job could not be built"
	reasonNoXTKS     = "calendar XTKS is not loaded"

	reasonNoEventsDSN = "OT_PG_DSN_EVENTS is not set"
	reasonNoAlphaKey  = "ALPHA_VANTAGE_API_KEY is not set"
)

// noKeySource stands in for the FRED source when FRED_API_KEY is empty: fred_series is left out, so it
// never runs, and the job exists only so that the ticker knows its schedule.
type noKeySource struct{}

func (noKeySource) Fetch(context.Context, sources.FetchPlan) ([]contracts.SeriesPoint, error) {
	return nil, errors.New("FRED_API_KEY is not set")
}

// startDisabled is the check of Decision 8 at process start: the left-out job ids with their reasons.
func startDisabled(cfg runOnceConfig, brokerUp bool) map[string]string {
	out := map[string]string{}
	for _, fam := range sortedJobFamilies() {
		if fam.startOff == nil {
			continue
		}
		if r := fam.startOff(cfg, brokerUp); r != "" {
			out[fam.id] = r
		}
	}
	switch {
	case !cfg.barsWired:
	case cfg.barDSN == "":
		for _, id := range barJobIDs() {
			out[id] = reasonNoBarDSN
		}
	case !brokerUp:
		for _, id := range barJobIDs() {
			out[id] = reasonBrokerDown
		}
	}
	return out
}

// prober re-runs the check of one left-out job. A passing check returns the job built anew and an empty
// reason; a failing one returns the reason. fred_series reads the key loaded at start, so with an empty
// key it fails again until the process restarts. The two broker jobs share the one fresh dial of a pass.
type prober struct {
	w      wiring
	log    *slog.Logger
	hasKey bool

	mu  sync.Mutex
	brk broker.Broker // the broker of the last passing dial, nil before one
}

func (p *prober) probe(ctx context.Context, id string) (contracts.Job, string) {
	if slices.Contains(barJobIDs(), id) {
		return p.probeBarJob(ctx, id)
	}
	if m, ok := marketOfInstance(jobEarningsRefresh, id); ok {
		// the lines are read once at start, so a missing one keeps the job out until the process restarts
		if r := p.w.off[id]; r != "" {
			return nil, r
		}
		j, err := p.w.factory.earningsRefresh(m)
		return p.built(id, j, err)
	}
	switch id {
	case jobFredSeries:
		if !p.hasKey {
			return nil, reasonNoFredKey
		}
		j, err := p.w.factory.fred()
		return p.built(id, j, err)
	case jobOptionEod, jobQuoteSnapshot:
		b, err := p.broker(ctx)
		if err != nil {
			return nil, reasonBrokerDown
		}
		if id == jobOptionEod {
			j, err := p.w.factory.optionEod(b)
			return p.built(id, j, err)
		}
		j, err := p.w.factory.quoteSnapshot(b)
		return p.built(id, j, err)
	case jobOptionEodIndex:
		return p.probeOptionEodIndex(ctx)
	case jobCalendarHoursUS, jobCalendarHoursJP:
		return p.probeHours(ctx, id)
	case jobOptionEodJP:
		// option_eod_jp checks the XTKS session for today before the broker
		if r := xtksReason(ctx, p.w.cal, p.w.factory.clk); r != "" {
			return nil, r
		}
		b, err := p.broker(ctx)
		if err != nil {
			return nil, reasonBrokerDown
		}
		j, err := p.w.factory.optionEodJP(b)
		return p.built(id, j, err)
	}
	if strings.HasPrefix(id, spotrefresh.IDPrefix) {
		b, err := p.broker(ctx)
		if err != nil {
			return nil, reasonBrokerDown
		}
		j, err := p.w.factory.spotRefresh(b, id)
		if errors.Is(err, errSpotNotWired) {
			return nil, reasonBuildJob
		}
		return p.built(id, j, err)
	}
	return p.probeFamily(ctx, id)
}

// probeFamily answers for a registered family without a case: it is built anew when only the broker held it; any other
// reason keeps it out until the process restarts.
func (p *prober) probeFamily(ctx context.Context, id string) (contracts.Job, string) {
	if _, ok := jobFamilies[id]; !ok {
		return nil, "unknown job"
	}
	switch r := p.w.off[id]; {
	case r == reasonBrokerDown && p.w.rebuild != nil:
		return p.rebuild(ctx, id)
	case r != "":
		return nil, r
	}
	return nil, reasonBuildJob
}

// rebuild builds the family id over the broker of the probe.
func (p *prober) rebuild(ctx context.Context, id string) (contracts.Job, string) {
	b, err := p.broker(ctx)
	if err != nil {
		return nil, reasonBrokerDown
	}
	j, reason, err := p.w.rebuild(ctx, id, b)
	switch {
	case err != nil:
		logBuildFailed(p.log, id, err)
		return nil, reasonBuildJob
	case reason != "":
		return nil, reason
	case j == nil:
		return nil, reasonBuildJob
	}
	return j, ""
}

// rebuilder runs the build of a family again, over copies of the job context and the factory of the start with brk as
// the broker that is up. What a build opens is kept until the end of the run only when it gives an enabled job; a
// failed or still held one is closed at once, because the probe repeats it.
func rebuilder(a *app, jc jobCtx, f jobFactory) func(context.Context, string, broker.Broker) (contracts.Job, string, error) {
	return func(ctx context.Context, id string, brk broker.Broker) (contracts.Job, string, error) {
		own, factory := jc, f
		own.f, own.brk, own.brokerUp = &factory, brk, true
		// the stand-in history client of a start without the broker is not reused: the build dials its own
		if _, stub := factory.hist.(unreachableHistory); stub {
			factory.hist = nil
		}
		opened := &closerSet{}
		own.extra = opened
		j, reason, err := jobFamilies[id].build(ctx, a, &own)
		if err != nil || reason != "" || j == nil {
			opened.closeAll()
		} else {
			jc.extra.addCloser(opened)
		}
		return j, reason, err
	}
}

// probeHours builds a calendar_hours job anew once the broker is up, over the notice store opened at start. A job
// left out for want of that store stays out until the process restarts.
func (p *prober) probeHours(ctx context.Context, id string) (contracts.Job, string) {
	if p.w.factory.hours == nil {
		return nil, reasonBuildJob
	}
	b, err := p.broker(ctx)
	if err != nil {
		return nil, reasonBrokerDown
	}
	j, err := p.w.factory.calendarHours(id, b, p.w.factory.hours, p.log)
	return p.built(id, j, err)
}

// xtksReason is reasonNoXTKS when the XTKS calendar answers an error for today, or when there is no calendar,
// else "".
func xtksReason(ctx context.Context, cal clock.Calendar, clk clock.Clock) string {
	if cal == nil {
		return reasonNoXTKS
	}
	if _, err := cal.Session(ctx, calendarXTKS, contracts.Day(clk.Now().UTC().Format("2006-01-02"))); err != nil {
		return reasonNoXTKS
	}
	return ""
}

func (p *prober) built(id string, j contracts.Job, err error) (contracts.Job, string) {
	if err != nil {
		logBuildFailed(p.log, id, err)
		return nil, reasonBuildJob
	}
	return j, ""
}

// probeOptionEodIndex answers the broker-down reason when the broker is not up, otherwise the job built anew.
func (p *prober) probeOptionEodIndex(ctx context.Context) (contracts.Job, string) {
	b, err := p.broker(ctx)
	if err != nil {
		return nil, reasonBrokerDown
	}
	if p.w.factory.indexDepsMissing() {
		return nil, reasonBuildJob
	}
	j, err := p.w.factory.optionEodIndex(b, optioneod.NewIndex, nil)
	return p.built(jobOptionEodIndex, j, err)
}

func (p *prober) broker(ctx context.Context) (broker.Broker, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.brk != nil {
		return p.brk, nil
	}
	b, err := p.w.dial(ctx)
	if err != nil {
		return nil, err
	}
	p.brk = b
	return b, nil
}

// swapReconciler is the Reconciler and Prober the ticker holds. Reconcile runs the current reconciler,
// which was built from the enabled jobs; a passing Probe builds the job anew, builds a new reconciler from
// the enabled jobs plus that job and swaps it under the mutex, so no restart is needed.
type swapReconciler struct {
	mu      sync.Mutex
	cur     runner.Reconciler
	enabled []contracts.Job
	build   func([]contracts.Job) runner.Reconciler
	probe   func(ctx context.Context, id string) (contracts.Job, string)
	log     *slog.Logger
}

var (
	_ runner.Reconciler = (*swapReconciler)(nil)
	_ runner.Prober     = (*swapReconciler)(nil)
)

func newSwapReconciler(
	enabled []contracts.Job, build func([]contracts.Job) runner.Reconciler,
	probe func(context.Context, string) (contracts.Job, string), log *slog.Logger,
) *swapReconciler {
	return &swapReconciler{cur: build(enabled), enabled: enabled, build: build, probe: probe, log: log}
}

func (s *swapReconciler) Reconcile(ctx context.Context, day contracts.Day) error {
	s.mu.Lock()
	cur := s.cur
	s.mu.Unlock()
	return cur.Reconcile(ctx, day)
}

// Woken is that of the current reconciler; false when it has none.
func (s *swapReconciler) Woken() bool {
	s.mu.Lock()
	cur := s.cur
	s.mu.Unlock()
	w, ok := cur.(interface{ Woken() bool })
	return ok && w.Woken()
}

// NextWake is that of the current reconciler; ok is false when it cannot say when to check next.
func (s *swapReconciler) NextWake() (time.Time, string, bool) {
	s.mu.Lock()
	cur := s.cur
	s.mu.Unlock()
	w, ok := cur.(interface {
		NextWake() (time.Time, string, bool)
	})
	if !ok {
		return time.Time{}, "", false
	}
	return w.NextWake()
}

// CheckSlot is that of the current reconciler; one without it reconciles day in full.
func (s *swapReconciler) CheckSlot(ctx context.Context, day contracts.Day, jobIDs []string, spawn runner.Spawn) error {
	s.mu.Lock()
	cur := s.cur
	s.mu.Unlock()
	c, ok := cur.(interface {
		CheckSlot(context.Context, contracts.Day, []string, runner.Spawn) error
	})
	if !ok {
		return cur.Reconcile(ctx, day)
	}
	return c.CheckSlot(ctx, day, jobIDs, spawn)
}

// current returns the jobs the reconciler may run, the enabled ones plus every job a probe brought back, and
// whether a reconciler is built at all.
func (s *swapReconciler) current() ([]contracts.Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]contracts.Job(nil), s.enabled...), s.cur != nil
}

// Probe returns "" when the job id is back and now part of the reconciler, else the reason it stays out.
// Each rebuild re-probes the enabled option_eod_jp and builds the new reconciler without it when the reason
// is reasonNoXTKS (Decision 13); the job stays in enabled, so a later probe can bring it back.
func (s *swapReconciler) Probe(ctx context.Context, id string) string {
	job, reason := s.probe(ctx, id)
	if reason != "" {
		return reason
	}
	s.mu.Lock()
	s.enabled = append(append([]contracts.Job(nil), s.enabled...), job)
	enabled := s.enabled
	s.mu.Unlock()
	run := enabled
	for _, j := range enabled {
		if j.ID() != jobOptionEodJP || id == jobOptionEodJP {
			continue
		}
		if _, r := s.probe(ctx, jobOptionEodJP); r == reasonNoXTKS {
			s.log.Warn(reasonNoXTKS, "component", "ot", "job", jobOptionEodJP)
			run = withoutJob(enabled, jobOptionEodJP)
		}
		break
	}
	s.mu.Lock()
	s.cur = s.build(run)
	s.mu.Unlock()
	s.log.Info("job back in the schedule", "component", "ot", "job", id)
	return ""
}

func withoutJob(js []contracts.Job, id string) []contracts.Job {
	out := make([]contracts.Job, 0, len(js))
	for _, j := range js {
		if j.ID() != id {
			out = append(out, j)
		}
	}
	return out
}

// logBuildFailed leaves the cause of a failed job build in the log; the reason handed to the scheduler holds none.
func logBuildFailed(log *slog.Logger, id string, err error) {
	log.Warn("job build failed", "component", "ot", "job", id, "err", err)
}

// probeBarJob is the probe of the three jobs that need the bar line and the broker; the line is read once at start, so a
// missing one keeps them out until the process restarts. fx_intraday needs no history client.
func (p *prober) probeBarJob(ctx context.Context, id string) (contracts.Job, string) {
	if p.w.barsDSNOff != "" {
		return nil, p.w.barsDSNOff
	}
	b, err := p.broker(ctx)
	if err != nil {
		return nil, reasonBrokerDown
	}
	if id == jobFxIntraday {
		j, err := p.w.factory.fxIntraday(b)
		return p.built(id, j, err)
	}
	h, err := p.w.dialHistory(ctx)
	if err != nil {
		return nil, reasonBrokerDown
	}
	var j contracts.Job
	if m, ok := barsMarketOf(id); ok {
		j, err = p.w.factory.barsRefresh(b, h, m)
	} else {
		j, err = p.w.factory.fxRefresh(b, h)
	}
	return p.built(id, j, err)
}

// barJobIDs are the ids of the jobs that need the bar line: every bars_refresh instance, fx_refresh and fx_intraday.
func barJobIDs() []string {
	return append(marketIDsOf(jobBarsRefresh), jobFxRefresh, jobFxIntraday)
}

// barsMarketOf is the market of the bars_refresh instance id; false for any other job.
func barsMarketOf(id string) (shared.Market, bool) { return marketOfInstance(jobBarsRefresh, id) }
