package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	jobrunfig "github.com/andrewrong/optdesk/internal/compute/jobrun"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/pages"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/finding"
	"github.com/andrewrong/optdesk/internal/store/findingpg"
	"github.com/andrewrong/optdesk/internal/store/gatewaystate"
	"github.com/andrewrong/optdesk/internal/store/gatewaystatepg"
	"github.com/andrewrong/optdesk/internal/store/ops"
	"github.com/andrewrong/optdesk/internal/store/workitempg"
)

// Design: docs/design/data-health.md#Interface (entry 6).

// siteDataHealthRoute is the address of the page data_health_page under the site root.
const siteDataHealthRoute = "data-health"

const (
	// dataHealthName is the name of the page for ot page.
	dataHealthName = "data_health_page"
	// siteDataHealthKey is the key of the coverage reader that the site opener puts in siteReaders.ext.
	siteDataHealthKey = "data_health_coverage"
	// siteDataHealthChecksKey is the key of the finding reader of the data check block.
	siteDataHealthChecksKey = "data_health_checks"
	// siteDataHealthWorkKey is the key of the work ledger reader of the completion block.
	siteDataHealthWorkKey = "data_health_work"
	// extDataHealth is the name of the openers in the ext deps.
	extDataHealth = "data_health"
)

// dataHealthDeps are the openers of the page, in the ext deps so that wire.go holds nothing of the page.
type dataHealthDeps struct {
	openCoverage coverage.OpenFunc
	// openChecks opens the reader of the data check findings; nil gives no reader and no gap.
	openChecks finding.OpenReaderFunc
	// openWork opens the reader of the work ledger; nil gives no reader, and the page no completion block.
	openWork func(ctx context.Context, dsn string) (workReader, error)
}

// workReader is what the completion block reads of the work ledger.
type workReader interface {
	data_health_page.WorkItems
	Close() error
}

func init() {
	extDeps[extDataHealth] = func() any {
		return dataHealthDeps{openCoverage: ops.OpenCoverage, openChecks: findingpg.OpenReader, openWork: openWorkReader}
	}
	registerPage(pageFamily{name: dataHealthName, route: siteDataHealthRoute, order: 130, build: buildDataHealth, named: dataHealthPageNamed})
	siteOpeners[siteDataHealthKey] = openDataHealthCoverage
	siteOpeners[siteDataHealthChecksKey] = openDataHealthChecks
	siteOpeners[siteDataHealthWorkKey] = openDataHealthWork
}

// openDataHealthChecks opens the finding reader with the pages line. Without an opener or the line, or when it
// cannot be opened, it gives no reader and goes on: the block is then absent and carries no gap.
func openDataHealthChecks(ctx context.Context, a *app, track func(io.Closer, error) bool) (any, bool) {
	d, ok := a.deps.ext[extDataHealth].(dataHealthDeps)
	if !ok || d.openChecks == nil {
		return nil, true
	}
	env, err := a.envFile()
	if err != nil || env[pagesDSNName] == "" {
		return nil, true
	}
	r, err := d.openChecks(ctx, env[pagesDSNName])
	if err != nil || r == nil {
		return nil, true
	}
	track(r, nil)
	return r, true
}

// openWorkReader opens the work ledger for the page; the pages role may read its view.
func openWorkReader(ctx context.Context, dsn string) (workReader, error) {
	st, err := workitempg.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	r, ok := st.(workReader)
	if !ok {
		return nil, errors.Join(errors.New("the work ledger cannot list its unfinished items"), st.Close())
	}
	return r, nil
}

// openDataHealthWork opens the work ledger reader with the pages line. Without an opener or the line, or when it
// cannot be opened, it gives no reader and goes on: the page then has no completion block.
func openDataHealthWork(ctx context.Context, a *app, track func(io.Closer, error) bool) (any, bool) {
	d, ok := a.deps.ext[extDataHealth].(dataHealthDeps)
	if !ok || d.openWork == nil {
		return nil, true
	}
	env, err := a.envFile()
	if err != nil || env[pagesDSNName] == "" {
		return nil, true
	}
	r, err := d.openWork(ctx, env[pagesDSNName])
	if err != nil || r == nil {
		a.log.Warn("work ledger reader not opened", "component", "ot", "status", "failed", "err", causeText(err))
		return nil, true
	}
	track(r, nil)
	return r, true
}

// openDataHealthCoverage opens the coverage reader with the pages line. Without an opener or the line it gives no
// reader and goes on: the page is then the gap coverage_unavailable.
func openDataHealthCoverage(ctx context.Context, a *app, track func(io.Closer, error) bool) (any, bool) {
	d, ok := a.deps.ext[extDataHealth].(dataHealthDeps)
	if !ok || d.openCoverage == nil {
		return nil, true
	}
	env, err := a.envFile()
	if err != nil {
		return nil, false
	}
	if env[pagesDSNName] == "" {
		return nil, true
	}
	r, err := d.openCoverage(ctx, env[pagesDSNName])
	if !track(r, err) {
		return nil, false
	}
	return r, true
}

// openGatewayStateReader opens the gateway state reader with the pages line; a package variable so that the tests,
// which have no database, install a fake.
var openGatewayStateReader gatewaystate.OpenReaderFunc = gatewaystatepg.OpenReader

// gatewayStates reads the rows of the gateway state once, with the pages line. Without the line it gives nil.
func gatewayStates(ctx context.Context, a *app) ([]gatewaystate.State, error) {
	env, err := a.envFile()
	if err != nil {
		return nil, fmt.Errorf("read the env file: %w", err)
	}
	if env[pagesDSNName] == "" {
		return nil, nil
	}
	r, err := openGatewayStateReader(ctx, env[pagesDSNName])
	if err != nil {
		return nil, fmt.Errorf("open the gateway state reader: %w", err)
	}
	if r == nil {
		return nil, nil
	}
	defer func() { _ = r.Close() }()
	return r.States(ctx)
}

// gatewaySinces gives the start of the stored value of each gateway state by alias. Without a gateway, without the
// pages line, or when the open or the read fails it gives nil: the since-line is an addition and its absence is no gap.
func gatewaySinces(ctx context.Context, a *app, src gatewaySource) map[string]time.Time {
	if len(src.entries) == 0 {
		return nil
	}
	rows, err := gatewayStates(ctx, a)
	if err != nil || rows == nil {
		return nil
	}
	out := make(map[string]time.Time, len(rows))
	for _, s := range rows {
		out[s.Alias] = s.Since
	}
	return out
}

// buildDataHealth builds data_health_page per request. With the owner edit on the page carries the form of the
// job console post; without it the form is nil and no cell has a button.
func buildDataHealth(ctx context.Context, a *app, clk clock.Clock, dayFlag string, rd siteReaders) ([]byte, error) {
	day, err := dayOrDefault(clk, dayFlag)
	if err != nil {
		return nil, err
	}
	var form *data_health_page.Form
	if rd.edit != nil {
		tok := ownerDummyToken()
		form = &data_health_page.Form{PostPath: "/" + jobConsolePostRoute, Expires: tok.Expires, MAC: tok.MAC}
	}
	in := dataHealthInput(ctx, a, clk.Now().UTC(), day, rd)
	in.Form = form
	return data_health_page.Build(ctx, in)
}

// dataHealthInput is the input of the page over the readers of the site, without the owner's form.
func dataHealthInput(ctx context.Context, a *app, now time.Time, day contracts.Day, rd siteReaders) data_health_page.Input {
	cov, _ := siteReaderOf[coverage.Reader](rd, siteDataHealthKey)
	checks, _ := siteReaderOf[finding.Reader](rd, siteDataHealthChecksKey)
	work, _ := siteReaderOf[data_health_page.WorkItems](rd, siteDataHealthWorkKey)
	src, _ := gatewaySourceOf(a)
	var cal clock.Calendar
	if rd.sessions != nil && a.deps.newCalendar != nil {
		cal = a.deps.newCalendar(rd.sessions)
	}
	return data_health_page.Input{OptionOpen: optionReasonReader(rd),
		Now: now, Today: day, Cov: cov, Log: a.log, Checks: checks, ReportLines: reportLinesOf(a), Jobs: dataHealthJobs(),
		Runs: rd.jobRuns, Figures: jobrunfig.Figures, Gateways: pageGateways(src.read(ctx), gatewaySinces(ctx, a, src)),
		Gaps: rd.gaps, Work: work, Zone: a.profile.Zone, WindowEnd: pageWindows(cal),
	}
}

// dataHealthPageNamed gives the page to ot page: the demo profile and a missing line give no reader.
func dataHealthPageNamed(ctx context.Context, a *app) (pages.Page, func(), error) {
	var rd siteReaders
	closeFn := func() {}
	if a.profile.Name != "demo" {
		env, err := a.envFile()
		if err != nil {
			return pages.Page{}, nil, err
		}
		if env[pagesDSNName] != "" {
			r, closeAll, err := openSiteReaders(ctx, a)
			if err != nil {
				return pages.Page{}, nil, err
			}
			rd, closeFn = r, closeAll
		}
	}
	build := func(ctx context.Context, _ store.SeriesReader, day contracts.Day, now time.Time) ([]byte, error) {
		return data_health_page.Build(ctx, dataHealthInput(ctx, a, now.UTC(), day, rd))
	}
	return pages.Page{Meta: pages.Meta{Name: dataHealthName, Schema: "page.data_health_page.v1"}, Build: build}, closeFn, nil
}

// dataHealthManifest is what the page reads of one job besides jobTable: the calendar and the ledger datasets its
// Plan keys name (the same for every day).
type dataHealthManifest struct {
	calendar string
	datasets []string
}

const (
	calUS = instrumentclass.CalendarUS
	calJP = instrumentclass.CalendarJP
)

// dataHealthManifests is by job id; a job of jobTable missing here is in dataHealthNoLedger.
var dataHealthManifests = withMarketManifests(map[string]dataHealthManifest{
	"fred_series":             {calUS, []string{"obs.series_point"}},
	"fundamentals":            {calUS, []string{"obs.fundamental_fact"}},
	"compute_figures":         {calUS, []string{"readings.reading"}},
	"option_candidates":       {calUS, []string{"candidates.option_candidate"}},
	"book_risk":               {calUS, []string{"strategy.result"}},
	"account_capture":         {calUS, []string{"account.capture"}},
	"statement_capture":       {calUS, []string{"account.capture"}},
	"position_marks":          {calUS, []string{"account.position_mark"}},
	"earnings_refresh":        {calUS, []string{"obs.earnings_date"}},
	"dividend_capture":        {calUS, []string{"obs.dividend_expectation"}},
	"option_eod":              {calUS, []string{"obs.option_eod"}},
	"option_eod_jp":           {calJP, []string{"obs.option_eod_jp"}},
	"option_eod_index":        {calUS, []string{"obs.option_eod_index"}},
	"quote_snapshot":          {calUS, []string{"obs.quote_snapshot"}},
	"calendar_refresh":        {calUS, []string{"master.session_day"}},
	"calendar_hours_us":       {calUS, []string{"master.session_hours_notice"}},
	"calendar_hours_jp":       {calJP, []string{"master.session_hours_notice"}},
	"underlying_resolve":      {calUS, []string{"settings.underlying"}},
	"fx_refresh":              {fxCalendarID(), []string{"obs.fx_rate"}},
	"iv_history":              {calUS, []string{"readings.reading"}},
	"option_list_preopen":     {calUS, []string{"master.option_list"}},
	"option_list_zone":        {calUS, []string{"master.option_list"}},
	"option_list_preopen_jp":  {calJP, []string{"master.option_list.jp"}},
	"bars_refresh":            {calUS, []string{"obs.price_bar"}},
	"option_open":             {calUS, []string{"obs.option_open"}},
	"option_open_jp":          {calJP, []string{"obs.option_open.jp"}},
	"option_open_plan":        {calUS, []string{"plan.option_open_item"}},
	"option_open_plan_jp":     {calJP, []string{"plan.option_open_item.jp"}},
	"option_open_resolve":     {calUS, []string{"master.option_contract"}},
	"option_open_resolve_jp":  {calJP, []string{"master.option_contract.jp"}},
	"option_open_resolve_gap": {calUS, []string{"master.option_contract.gap"}},
	"option_candidates_jp":    {calJP, []string{"candidates.option_candidate"}},
	"option_ledger":           {calUS, []string{"optionledger.flex_trade_row"}},
	"macro_events":            {calUS, []string{"obs.macro_event"}},
})

// dataHealthNoLedger is the fixed list of the jobs of jobTable that store no ledger dataset, with the reason. recon_bars is the one that stores
// a run of its own; a job added to jobTable without a dataset goes here with its reason.
var dataHealthNoLedger = withMarketReasons(map[string]string{
	"recon_bars":      "it stores a reconciliation run and no ledger dataset",
	"master_filings":  "it stores SEC filings as they are filed, a few a quarter, with no daily key to expect",
	"data_check":      "it stores a check run and no ledger dataset",
	"spot_refresh_us": "it keeps the one latest-price row per instrument of obs.spot_price, a cache with no daily key to expect",
	"spot_refresh_jp": "it keeps the one latest-price row per instrument of obs.spot_price, a cache with no daily key to expect",
	"fx_intraday":     "it writes the row of the day of obs.fx_rate that fx_refresh finishes, and the page counts that row under fx_refresh",
})

// dataHealthPresentOnly is the fixed list of jobs whose past-day run stores today's source under the day
// (Decision 5).
var dataHealthPresentOnly = []string{"earnings_refresh", "dividend_capture"}

// dataHealthAnyDayJobs are the jobs the page and the catch-up pass treat as any-day although jobTable has them
// today-only: the run of iv_history reads the history bars up to the asked day, so a past day gives the same
// result, and the console host runs a today-only job for any day.
var dataHealthAnyDayJobs = []string{"iv_history"}

// dataHealthDueJobs are the jobs that are not once per market and show a due time on the page: the time is the start
// the rules of the job give on a normal session day (dueOf). The market instances that show one are marked by
// marketDecl.due. Which jobs show a time is a decision of the page; when it is shown it is never written down again.
var dataHealthDueJobs = []string{
	"fred_series", "fundamentals", "macro_events", "account_capture", "option_eod", "option_eod_jp", "option_eod_index",
	"option_open", "option_open_jp", "option_open_plan", "option_open_plan_jp",
	"option_open_resolve", "option_open_resolve_jp", "option_open_resolve_gap", "option_ledger",
}

// regularHours is the normal session day of each market calendar, local to its zone: the open and close "HHMM".
var regularHours = map[string]struct{ zone, open, close string }{
	instrumentclass.CalendarUS: {"America/New_York", "0930", "1600"},
	instrumentclass.CalendarJP: {"Asia/Tokyo", "0900", "1530"},
}

// dueOf is the local time "HH:MM" and the zone of the first start a job has on a normal session day, from its rules: a
// time anchor is the offset itself in its zone, a session anchor is the open or close of the calendar on its regular
// hours plus the offset. Empty for a job with no slot or a calendar without regular hours.
func dueOf(r runner.JobRules) (dueAt, zone string) {
	if !r.Scheduled {
		return "", ""
	}
	if r.Anchor == shared.AnchorTime {
		return time.Time{}.Add(r.Offset).Format("15:04"), r.Zone
	}
	h, ok := regularHours[r.Calendar]
	if !ok {
		return "", ""
	}
	at := h.open
	if r.Anchor == shared.AnchorClose {
		at = h.close
	}
	t, err := time.Parse("1504", at)
	if err != nil {
		return "", ""
	}
	return t.Add(r.Offset).Format("15:04"), h.zone
}

// dataHealthShowsDue reports whether the page shows a due time for the job id.
func dataHealthShowsDue(id string) bool {
	if d, _, ok := marketOfID(id); ok {
		return d.due
	}
	return slices.Contains(dataHealthDueJobs, id)
}

// productionRules is the JobRules of every production job by job id, from the constructors of the jobs (rules_jobs.go),
// built on first use.
var productionRules = sync.OnceValue(func() map[string]runner.JobRules {
	out := map[string]runner.JobRules{}
	mk, err1 := buildMarketRuleJobs(nil)
	op, err2 := buildOptionRuleJobs()
	rm, err3 := buildRemainingRuleJobs()
	if err := errors.Join(err1, err2, err3); err != nil {
		slog.Error("rules of the production jobs unavailable", "component", "ot", "err", err)
	}
	for _, j := range mk {
		out[j.ID()] = runner.RulesOf(j)
	}
	for _, m := range []map[string]contracts.Job{op, rm} {
		for _, j := range m {
			out[j.ID()] = runner.RulesOf(j)
		}
	}
	return out
})

// dataHealthJobs builds the jobs of the page from jobTable, one per row in its order, and the manifests.
func dataHealthJobs() []data_health_page.Job {
	out := make([]data_health_page.Job, 0, len(jobTable))
	rules := productionRules()
	for _, r := range jobTable {
		m := dataHealthManifests[r.ID]
		zone, dueAt := r.Zone, ""
		if d, _, ok := marketOfID(r.ID); ok && zone == "" {
			zone = d.zone
		}
		if dataHealthShowsDue(r.ID) {
			var ruleZone string
			dueAt, ruleZone = dueOf(rules[r.ID])
			if zone == "" {
				zone = ruleZone
			}
		}
		kind := r.Kind
		if slices.Contains(dataHealthAnyDayJobs, r.ID) {
			kind = data_health_page.KindAnyDay
		}
		out = append(out, data_health_page.Job{
			ID: r.ID, Kind: kind, Zone: zone, WhyText: r.Text,
			Datasets: slices.Clone(m.datasets), Calendar: m.calendar,
			PresentOnly: slices.Contains(dataHealthPresentOnly, baseIDOf(r.ID)), DueAt: dueAt,
		})
	}
	return out
}
