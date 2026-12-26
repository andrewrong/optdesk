// completion_items.go finds the items that are not finished: those of the work ledger from the ledger, those of the
// other jobs from the plan and the run records.
package data_health_page

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/runview"
	"github.com/andrewrong/optdesk/internal/store/workitemapi"
)

const (
	// completionDays is the number of session days a category has a level for.
	completionDays = 10
)

// FirstDay is the first day the completion block has a level for, of the session days of XNYS up to today, ascending;
// "" without one. The history of the work ledger is recorded from it on, for the jobs of every calendar.
func FirstDay(us []contracts.Day) contracts.Day {
	if len(us) == 0 {
		return ""
	}
	return us[max(len(us)-completionDays, 0)]
}

// The reason codes of a run that say why a key is not finished.
const (
	runPartial = "partial"
	runExpired = "expired"
	// The key was given up after its runs crashed.
	runCrashedRepeatedly = "crashed_repeatedly"
	runUpstreamMissing   = "upstream_missing"
	runUpstreamPartial   = "upstream_partial"
	runMissedWindow      = "missed_window"
	runWindowPassed      = "window_passed"
	runOutage            = "outage"
	// The source had not published yet when it was asked.
	runEmptyBeforeClose = "empty_before_close"
	runEarly            = "early"
	// The run came back empty and the key is asked again.
	runEmptyRun = "empty_run"
	// The status of a run that was not cut.
	runDone = "done"
)

// ledgerJobs are the datasets of the work ledger with the job of each; workName is the name of its items.
var ledgerJobs = map[string]struct{ job, name string }{
	"obs.series_point":      {"fred_series", zhJobFred},
	"fred_series.refresh":   {"fred_series", zhJobFred},
	"obs.price_bar":         {"bars_refresh", zhJobBars},
	"obs.price_bar.history": {"bars_refresh", zhJobBarsHistory},
	"obs.fx_rate":           {"fx_refresh", zhJobFx},
	"obs.fx_rate.refresh":   {"fx_refresh", zhJobFx},
	readingDataset:          {"iv_history", zhJobIv},

	accountDataset:                {"account_capture", zhJobAccount},
	"account.position_mark":       {"position_marks", zhJobMarks},
	"account.position_mark.jp":    {"position_marks_jp", zhJobMarks},
	"optionledger.flex_trade_row": {"option_ledger", zhJobLedger},

	// The option jobs: an item is a stock, a slot of the quotes or the one key of a plan or list job.
	"obs.option_open":           {"option_open", zhJobOptionOpen},
	"obs.option_open.jp":        {"option_open_jp", zhJobOptionOpen},
	"obs.option_eod":            {"option_eod", zhJobOptionEod},
	"obs.option_eod_jp":         {"option_eod_jp", zhJobOptionEod},
	"obs.option_eod_index":      {"option_eod_index", zhJobOptionEod},
	"obs.quote_snapshot":        {"quote_snapshot", zhJobQuotes},
	"master.option_contract":    {"option_open_resolve", zhJobOptionResolve},
	"master.option_contract.jp": {"option_open_resolve_jp", zhJobOptionResolve},
	"master.option_contract.gap": {"option_open_resolve_gap",
		zhJobOptionResolve},
	"plan.option_open_item":    {"option_open_plan", zhJobOptionPlan},
	"plan.option_open_item.jp": {"option_open_plan_jp", zhJobOptionPlan},
	"master.option_list":       {"option_list_preopen", zhJobOptionList},
	"master.option_list.jp":    {"option_list_preopen_jp", zhJobOptionList},
}

// scheduledDatasets are those of the jobs that run by their schedule alone: a slot that failed is not filled, so it
// is no item.
var scheduledDatasets = map[string]bool{"obs.spot_price": true}

// The items of the account captures: those of the snapshot are of the subject snapshotSubject, the others are the
// statement of an account.
const (
	accountDataset  = "account.capture"
	snapshotSubject = "daily"
)

const historyDataset = "obs.price_bar.history"

// ledgerOwned says the items of the dataset are those of the work ledger, not of the plan. The readings dataset is
// shared: only its implied volatility keys are of the ledger.
func ledgerOwned(dataset string) bool {
	_, ok := ledgerJobs[dataset]
	return ok && dataset != readingDataset
}

// ivKeyPrefix starts the subject keys of the readings dataset that are the ledger's: the implied volatility.
const ivKeyPrefix = "market.iv_ibkr|"

var jobNames = map[string]string{
	"bars_refresh": zhJobBars, "spot_refresh_us": zhJobSpot, "spot_refresh_jp": zhJobSpot, "fx_refresh": zhJobFx,
	"fx_intraday": zhJobFx, "underlying_resolve": zhJobUnderlying, "option_eod": zhJobOptionEod,
	"option_eod_index": zhJobOptionEod, "quote_snapshot": zhJobQuotes, "iv_history": zhJobIv,
	"option_open": zhJobOptionOpen, "option_open_plan": zhJobOptionPlan, "option_open_resolve": zhJobOptionResolve,
	"option_open_resolve_gap": zhJobOptionResolve, "option_list_preopen": zhJobOptionList,
	"option_list_zone": zhJobOptionList, "fred_series": zhJobFred, "macro_events": zhJobMacroEvents,
	"fundamentals": zhJobFundamentals, "earnings_refresh": zhJobEarnings, "dividend_capture": zhJobDividends,
	"master_filings": zhJobFilings, "calendar_refresh": zhJobCalendar, "calendar_hours_us": zhJobHours,
	"calendar_hours_jp": zhJobHours, "account_capture": zhJobAccount, "statement_capture": zhJobStatement,
	"position_marks": zhJobMarks, "option_ledger": zhJobLedger, "compute_figures": zhJobFigures,
	"option_candidates": zhJobCandidates, "book_risk": zhJobRisk, "data_check": zhJobCheck, "recon_bars": zhJobRecon,
}

func jobName(id string) string {
	for _, k := range []string{id, strings.TrimSuffix(id, jpSuffix)} {
		if n, ok := jobNames[k]; ok {
			return n
		}
	}
	return zhJobOther
}

// itemName is the name of the job with what the key is about.
func itemName(job, subject string) string {
	s := subject[strings.LastIndex(subject, "|")+1:]
	for _, prefix := range []string{"sym:", "edinet:", "index:"} {
		s = strings.TrimPrefix(s, prefix)
	}
	// The subject of a snapshot names no account.
	if s == snapshotSubject {
		s = ""
	}
	return strings.TrimSpace(job + " " + s)
}

// completionRead is what one build of the block reads.
type completionRead struct {
	in          Input
	open        []OpenItem
	confirmed   []OpenItem
	work        []workitemapi.Item // the unfinished items of the ledger
	recorded    []workitemapi.Key  // the items of every state
	repeatPulls int
	sessions    map[string][]contracts.Day // by calendar, up to today, ascending
	days        []contracts.Day            // the session days with a level
	levels      map[string]map[contracts.Day]string
	runs        map[contracts.Day][]runview.Row
}

func readCompletion(ctx context.Context, in Input) (*completionRead, error) {
	r := &completionRead{in: in, sessions: map[string][]contracts.Day{},
		levels: map[string]map[contracts.Day]string{}, runs: map[contracts.Day][]runview.Row{}}
	us, err := r.sessionsOf(ctx, defaultCal)
	if err != nil {
		return nil, err
	}
	first, _ := slices.BinarySearch(us, FirstDay(us))
	r.days = us[first:]
	since, err := r.lookback()
	if err != nil {
		return nil, err
	}
	if r.work, err = in.Work.Unfinished(ctx, since); err != nil {
		return nil, err
	}
	if r.recorded, err = in.Work.Recorded(ctx, since); err != nil {
		return nil, err
	}
	cells, err := r.cells(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.planned(ctx, cells); err != nil {
		return nil, err
	}
	if err := r.ledger(ctx); err != nil {
		return nil, err
	}
	if err := r.unrecorded(ctx, cells); err != nil {
		return nil, err
	}
	rows, err := r.runsOn(ctx, in.Today)
	if err != nil {
		return nil, err
	}
	r.repeatPulls = repeatPulls(rows)
	return r, nil
}

func (r *completionRead) lookback() (contracts.Day, error) {
	today, err := time.Parse(dayFormat, string(r.in.Today))
	if err != nil {
		return "", err
	}
	return contracts.Day(today.AddDate(0, 0, -coverage.LookbackDays).Format(dayFormat)), nil
}

func (r *completionRead) sessionsOf(ctx context.Context, calendar string) ([]contracts.Day, error) {
	if calendar == "" {
		calendar = defaultCal
	}
	if days, ok := r.sessions[calendar]; ok {
		return days, nil
	}
	from, err := r.lookback()
	if err != nil {
		return nil, err
	}
	s, err := r.in.Cov.Sessions(ctx, calendar, from, r.in.Today)
	if err != nil {
		return nil, err
	}
	r.sessions[calendar] = WindowDays(s, r.in.Today)
	return r.sessions[calendar], nil
}

func (r *completionRead) cells(ctx context.Context) ([]coverage.Cell, error) {
	from, err := r.lookback()
	if err != nil {
		return nil, err
	}
	return r.in.Cov.Cells(ctx, from, r.in.Today)
}

func (r *completionRead) runsOn(ctx context.Context, day contracts.Day) ([]runview.Row, error) {
	if rows, ok := r.runs[day]; ok {
		return rows, nil
	}
	rows, err := r.in.OptionOpen.RunsOn(ctx, day)
	if err != nil {
		return nil, err
	}
	r.runs[day] = rows
	return rows, nil
}

// repeatPulls counts the runs of a key that already had a run with data.
func repeatPulls(rows []runview.Row) int {
	got, n := map[string]bool{}, 0
	for _, x := range rows {
		k := x.Dataset + " " + x.Key
		switch {
		case got[k]:
			n++
		case x.Usable > 0 && x.ErrorCode == "" && !partialRun(x):
			got[k] = true
		}
	}
	return n
}

// mark raises the level of the category of the job on the day.
func (r *completionRead) mark(job string, day contracts.Day, level string) {
	key := categoryKey(job)
	if r.levels[key] == nil {
		r.levels[key] = map[contracts.Day]string{}
	}
	r.levels[key][day] = worse(r.levels[key][day], level)
}

func (r *completionRead) dayLevels(category string) []DayLevel {
	out := make([]DayLevel, 0, len(r.days))
	for _, d := range r.days {
		out = append(out, DayLevel{Day: d, Level: worse(LevelOK, r.levels[category][d])})
	}
	return out
}

// jobByID is the job of the page with the id; nil when there is none.
func (r *completionRead) jobByID(id string) *Job {
	i := slices.IndexFunc(r.in.Jobs, func(j Job) bool { return j.ID == id })
	if i < 0 {
		return nil
	}
	return &r.in.Jobs[i]
}

// jpKey says the key is of a Tokyo stock.
func jpKey(subject string) bool {
	if strings.HasPrefix(subject, "edinet:") {
		return true
	}
	name := subject[strings.LastIndex(subject, "|")+1:]
	return len(name) == 4 && strings.Trim(name, "0123456789") == ""
}

// planJob is the job of the key of a planned dataset.
func (r *completionRead) planJob(dataset, subject string) *Job {
	job := jobOf(r.in.Jobs, dataset)
	if job == nil || !jpKey(subject) {
		return job
	}
	for i := range r.in.Jobs {
		if r.in.Jobs[i].Calendar == jpCalendar && slices.Contains(r.in.Jobs[i].Datasets, dataset) {
			return &r.in.Jobs[i]
		}
	}
	return job
}

// latestDay is the newest session day of the job whose time has come.
func (r *completionRead) latestDay(ctx context.Context, job *Job) (contracts.Day, error) {
	days, err := r.sessionsOf(ctx, job.Calendar)
	if err != nil {
		return "", err
	}
	localDay, local, haveZone := jobToday(job, r.in.Now, r.in.Today)
	for _, day := range slices.Backward(days) {
		if _, before := beforeSlot(&Cell{Day: day}, job, localDay, local, haveZone); !before {
			return day, nil
		}
	}
	return "", nil
}

// planned lists the items of the datasets outside the ledger on the latest day of their job, and marks the levels
// of the days by the items of each.
func (r *completionRead) planned(ctx context.Context, cells []coverage.Cell) error {
	for _, c := range cells {
		job := jobOf(r.in.Jobs, c.Dataset)
		if job == nil || ledgerOwned(c.Dataset) || scheduledDatasets[c.Dataset] || c.Missing+c.Partial+c.Expired+c.Unfillable+len(c.MissedKeys) == 0 {
			continue
		}
		latest, err := r.latestDay(ctx, job)
		if err != nil {
			return err
		}
		// A day whose time has not come says nothing yet.
		if c.Day > latest || (c.Day < latest && !slices.Contains(r.days, c.Day)) {
			continue
		}
		items, err := r.cellItems(ctx, c)
		if err != nil {
			return err
		}
		for _, it := range items {
			r.mark(it.Job, it.Day, it.level)
		}
		if c.Day == latest {
			r.open = append(r.open, items...)
		}
	}
	return nil
}

// runsOfKeys are the runs of the dataset on the day by key, the newest last.
func (r *completionRead) runsOfKeys(ctx context.Context, dataset string, day contracts.Day) (map[string][]runview.Row, error) {
	rows, err := r.runsOn(ctx, day)
	if err != nil {
		return nil, err
	}
	out := map[string][]runview.Row{}
	for _, x := range rows {
		if x.Dataset == dataset {
			out[x.Key] = append(out[x.Key], x)
		}
	}
	return out, nil
}

// openKeys are the keys of one cell that are not finished and can be named, each with why: those the cell names, and
// those whose newest run left them partial or expired, which the cell only counts. found is the number of the latter.
func openKeys(c coverage.Cell, runs map[string][]runview.Row) (why map[string]string, found int) {
	why = map[string]string{}
	for _, k := range c.MissingKeys {
		why[k] = zhWhyMissing
	}
	for _, k := range slices.Concat(c.MissedKeys, c.UnfillableKeys) {
		why[k] = zhWhyWindow
	}
	if c.Partial+c.Expired == 0 {
		return why, 0
	}
	for k, x := range runs {
		var reason string
		switch last := x[len(x)-1]; {
		case partialRun(last):
			reason = zhWhyPartial
		case last.ReasonCode == runExpired || last.ErrorCode != "":
			reason = zhWhyExpired
		default:
			continue
		}
		why[k] = reason
		found++
	}
	return why, found
}

// ledgerKey says the key is one of the work ledger: an implied volatility of the readings dataset, or a computed one
// that has an unfinished item of the day.
func (r *completionRead) ledgerKey(day contracts.Day, dataset, subject string) bool {
	return dataset == readingDataset && (strings.HasPrefix(subject, ivKeyPrefix) ||
		slices.ContainsFunc(r.work, func(w workitemapi.Item) bool {
			return w.DatasetID == dataset && w.SubjectKey == subject && w.Day == day && w.State != workitemapi.StateDone
		}))
}

// markedByRun says the newest run of a key, the runs given newest last, left it marked in the capture ledger, so the
// cell does not count it missing: the run closed the key, or it finished without an error and did not leave the key
// to be asked again.
func markedByRun(runs []runview.Row) bool {
	if len(runs) == 0 {
		return false
	}
	last := runs[len(runs)-1]
	switch last.ReasonCode {
	case runExpired, runCrashedRepeatedly, runPartial:
		return true
	case runEmptyBeforeClose, runEmptyRun, runEarly, runUpstreamMissing, runUpstreamPartial:
		return false
	}
	return last.Status == runDone && last.ErrorCode == ""
}

// unnamedLedgerKeys counts the missing keys of the cell that are of the work ledger and that the cell does not name.
// A key its run marked, as one answered empty or given up at the close, is not among the missing.
func (r *completionRead) unnamedLedgerKeys(c coverage.Cell, runs map[string][]runview.Row) int {
	n := 0
	for _, w := range r.work {
		if w.Day == c.Day && w.State != workitemapi.StateDone && w.DatasetID == readingDataset &&
			c.Dataset == readingDataset &&
			!slices.Contains(c.MissingKeys, w.SubjectKey) && !markedByRun(runs[w.SubjectKey]) {
			n++
		}
	}
	return n
}

// unnamedItems stand for the keys the cell counts and does not name: the ledger view names at most 20 of a state.
// When it names none, a run of the whole job and day can be asked for; otherwise they show once the named ones are done.
func (r *completionRead) unnamedItems(c coverage.Cell, runs map[string][]runview.Row, found int) []OpenItem {
	missing := max(c.Missing-len(c.MissingKeys)-r.unnamedLedgerKeys(c, runs), 0) + max(c.Partial+c.Expired-found, 0)
	passed := max(c.Unfillable-len(c.UnfillableKeys), 0)
	noneNamed := len(c.MissingKeys)+len(c.MissedKeys)+len(c.UnfillableKeys)+found == 0
	job := r.planJob(c.Dataset, "")
	item := func(count int, reason, level string) OpenItem {
		it := OpenItem{Job: job.ID, Day: c.Day, RunDay: c.Day, Name: fmt.Sprintf(zhNameUnnamed, jobName(job.ID), count),
			Count: count, Reason: reason, NextTry: zhNextPlanned, level: level}
		if c.Expired > 0 {
			it.level = LevelDown
		}
		return it
	}
	var out []OpenItem
	if missing > 0 {
		it := item(missing, zhWhyMissing, LevelWarn)
		it.WhyNot = zhNoRetryUnnamed
		if noneNamed {
			it.WhyNot = r.whyNot(job, it)
		}
		it.Retryable = it.WhyNot == ""
		out = append(out, it)
	}
	if passed > 0 {
		it := item(passed, zhWhyWindow, LevelDown)
		it.WhyNot = zhWhyWindow
		out = append(out, it)
	}
	return out
}

// partialRun says the run stored usable rows and did not finish its key.
func partialRun(x runview.Row) bool { return x.ReasonCode == runPartial || x.Status == runPartial }

// judgeRuns takes the reason and the count of attempts of an item from the runs of its key, the newest last. It is
// false when the newest run only found the value not published yet.
func judgeRuns(it *OpenItem, runs []runview.Row) bool {
	last := ""
	for _, x := range runs {
		last = x.ReasonCode
		if x.ErrorCode != "" || x.Usable == 0 || partialRun(x) {
			it.Attempts++
		}
	}
	switch last {
	case runEmptyBeforeClose, runEarly:
		return false
	case runUpstreamMissing, runUpstreamPartial:
		it.Reason = zhWhyUpstream
	case runOutage:
		it.Reason = zhWhyOutage
	case runMissedWindow, runWindowPassed:
		it.Reason = zhWhyWindow
	}
	return true
}

// cellItems are the items of one cell.
func (r *completionRead) cellItems(ctx context.Context, c coverage.Cell) ([]OpenItem, error) {
	runs, err := r.runsOfKeys(ctx, c.Dataset, c.Day)
	if err != nil {
		return nil, err
	}
	why, found := openKeys(c, runs)
	maps.DeleteFunc(why, func(k, _ string) bool { return r.ledgerKey(c.Day, c.Dataset, k) })
	var out []OpenItem
	for _, k := range slices.Sorted(maps.Keys(why)) {
		job := r.planJob(c.Dataset, k)
		it := OpenItem{Job: job.ID, Subject: k, Day: c.Day, RunDay: c.Day, Name: itemName(jobName(job.ID), k),
			Count: 1, Reason: why[k], NextTry: zhNextPlanned, level: LevelWarn}
		if !judgeRuns(&it, runs[k]) {
			continue
		}
		if it.Reason == zhWhyWindow || it.Reason == zhWhyOutage || it.Reason == zhWhyExpired {
			it.level = LevelDown
		}
		it.WhyNot = r.whyNot(job, it)
		it.Retryable = it.WhyNot == ""
		out = append(out, it)
	}
	return append(out, r.unnamedItems(c, runs, found)...), nil
}

// brokerJobs are the jobs whose source is the broker.
var brokerJobs = []string{"bars_refresh", "spot_refresh_us", "spot_refresh_jp", "fx_intraday", "underlying_resolve",
	"option_eod", "option_eod_index", "quote_snapshot", "iv_history", "account_capture", "position_marks"}

// sourceDown says the job reads the broker and no gateway has a connection.
func (r *completionRead) sourceDown(job string) bool {
	if len(r.in.Gateways) == 0 || !slices.ContainsFunc([]string{job, strings.TrimSuffix(job, jpSuffix)},
		func(id string) bool { return slices.Contains(brokerJobs, id) }) {
		return false
	}
	return !slices.ContainsFunc(r.in.Gateways, func(g GatewayInput) bool { return !ConnectionLost(g.Answered, g.State) })
}

// whyNot is why the item cannot be retried, "" when it can.
func (r *completionRead) whyNot(job *Job, it OpenItem) string {
	today, _, _ := jobToday(job, r.in.Now, r.in.Today)
	switch {
	case it.Reason == zhWhyUpstream || it.Reason == zhWhyWindow:
		return it.Reason
	case job.Kind == KindListedOnly:
		return zhNoRetryListed
	case job.Kind == KindTodayOnly && it.Day != today:
		if categoryKey(job.ID) == keyOptions {
			return zhWhyWindow
		}
		return zhNoRetryPast
	case it.Reason == zhWhyOutage || r.sourceDown(job.ID):
		return zhNoRetrySourceUp
	}
	return ""
}

// ledger lists the items of the work ledger.
func (r *completionRead) ledger(ctx context.Context) error {
	for _, w := range r.work {
		if err := r.ledgerItem(ctx, w); err != nil {
			return err
		}
	}
	return nil
}

func (r *completionRead) ledgerItem(ctx context.Context, w workitemapi.Item) error {
	job, name := r.jobOfItem(w)
	if job == nil || w.State == workitemapi.StateDone {
		return nil
	}
	runDay, err := r.runDay(ctx, job, w)
	if err != nil {
		return err
	}
	it := OpenItem{Job: job.ID, Subject: w.SubjectKey, Day: w.Day, RunDay: runDay, Name: itemName(name, w.SubjectKey),
		Count: 1, Attempts: w.Attempts, NextTry: zhNextPlanned, level: LevelWarn}
	// Asked and answered "no data" without a later value: it may only not be published yet.
	unpublished := w.State == workitemapi.StateRetry && w.Attempts == 0 && !w.FirstNoneAt.IsZero()
	if unpublished {
		it.Reason, it.NextTry, it.waiting = zhWhyNotPublished, r.in.ownerTime(w.NextTryAt), true
		it.WhyNot = it.Reason
		r.open = append(r.open, it)
		return nil
	}
	if w.State == workitemapi.StateConfirmedNone {
		it.Retryable = true
		r.confirmed = append(r.confirmed, it)
		return nil
	}
	switch {
	case w.State == workitemapi.StateGivenUp:
		it.Reason, it.NextTry, it.level = givenUpReason(w), zhNextNever, LevelDown
	case w.State == workitemapi.StateRunning:
		it.Reason = zhWhyRunning
	case w.Attempts > 0:
		it.Reason = zhWhyFailed
	default:
		it.Reason = zhWhyPending
	}
	if !w.NextTryAt.IsZero() && w.State != workitemapi.StateGivenUp {
		it.NextTry = r.in.ownerTime(w.NextTryAt)
	}
	it.WhyNot = r.whyNot(job, it)
	it.Retryable = it.WhyNot == ""
	latest, err := r.latestDay(ctx, job)
	if err != nil {
		return err
	}
	if w.Day <= latest {
		r.mark(job.ID, w.Day, it.level)
	}
	r.open = append(r.open, it)
	return nil
}

// jobOfItem is the job of an item of the work ledger and the name of its items; a nil job for an item of no job here.
func (r *completionRead) jobOfItem(w workitemapi.Item) (*Job, string) {
	of, ok := ledgerJobs[w.DatasetID]
	if !ok {
		return nil, ""
	}
	// The zone list and the pre-open list share a dataset.
	if w.DatasetID == "master.option_list" && w.SubjectKey == "zone" {
		of.job = "option_list_zone"
	}
	// The readings dataset holds the computed figures too, and the account captures the statements.
	if w.DatasetID == readingDataset && !strings.HasPrefix(w.SubjectKey, ivKeyPrefix) {
		of.job, of.name = "compute_figures", zhJobFigures
	}
	if w.DatasetID == accountDataset && w.SubjectKey != snapshotSubject {
		of.job, of.name = "statement_capture", zhJobStatement
	}
	if jp := r.jobByID(of.job + jpSuffix); jp != nil && jpKey(w.SubjectKey) {
		return jp, of.name
	}
	return r.jobByID(of.job), of.name
}

// runDay is the day a run for the item is asked for: the first session from its day on, and the latest day for a pull
// of the whole history.
func (r *completionRead) runDay(ctx context.Context, job *Job, w workitemapi.Item) (contracts.Day, error) {
	if w.DatasetID == historyDataset {
		return r.latestDay(ctx, job)
	}
	days, err := r.sessionsOf(ctx, job.Calendar)
	if err != nil {
		return "", err
	}
	i, _ := slices.BinarySearch(days, w.Day)
	if i < len(days) && i > 0 {
		return days[i], nil
	}
	return w.Day, nil
}
