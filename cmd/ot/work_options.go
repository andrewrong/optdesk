package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/instrumentclass"
	"github.com/andrewrong/optdesk/internal/jobs/optionopen"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the option jobs of the work ledger. Their items are one for each session
// and subject of today (a stock, a slot of quote_snapshot, the one key of a plan or list job). An item that is not
// there when its window closes is given up with what is missing.

// optionMissingText is the text, shown to the owner, of the number of contracts an item lacks.
//
//go:embed option_missing_zh.tmpl
var optionMissingText string

// The kinds of option job.
const (
	optionPull  = iota // the open pull: items by stock, judged by the answered share
	optionClose        // the close pulls: until the session close
	optionQuote        // quote_snapshot: three tries inside the window of a slot
	optionAux          // contracts, plans and lists: until the day ends
)

var optionJobs = map[string]struct {
	dataset string
	kind    int
	// order places the request among those of a day: a job reads what those before it store.
	order int
}{
	"option_open":             {"obs.option_open", optionPull, 2},
	"option_open_jp":          {"obs.option_open.jp", optionPull, 2},
	"option_open_resolve":     {"master.option_contract", optionAux, 0},
	"option_open_resolve_jp":  {"master.option_contract.jp", optionAux, 0},
	"option_open_resolve_gap": {"master.option_contract.gap", optionAux, 0},
	"option_list_preopen":     {"master.option_list", optionAux, 0},
	"option_list_zone":        {"master.option_list", optionAux, 0},
	"option_list_preopen_jp":  {"master.option_list.jp", optionAux, 0},
	"option_open_plan":        {"plan.option_open_item", optionAux, 1},
	"option_open_plan_jp":     {"plan.option_open_item.jp", optionAux, 1},
	"option_eod":              {"obs.option_eod", optionClose, 1},
	"option_eod_jp":           {"obs.option_eod_jp", optionClose, 1},
	"option_eod_index":        {"obs.option_eod_index", optionClose, 1},
	"quote_snapshot":          {"obs.quote_snapshot", optionQuote, 1},
}

func optionOrder(job string) (int, bool) {
	o, ok := optionJobs[job]
	return o.order, ok
}

// The waits after a failure inside a window.
var (
	pullWaits  = slices.Repeat([]time.Duration{5 * time.Minute}, 24)
	closeWaits = slices.Repeat([]time.Duration{15 * time.Minute}, 24)
	quoteWaits = []time.Duration{3 * time.Minute, 3 * time.Minute}
)

// optionRules is what an option job has beyond the other day sets.
type optionRules struct {
	// due and until are the window of an item; nil: the slot of the job and the end of the day.
	due   func(contracts.Day, string) (time.Time, bool)
	until func(contracts.Day, string) time.Time
	// missing says how many contracts of the item have an answer, of how many, after the run res; false when that is
	// not known.
	missing func(context.Context, workitem.Key, contracts.JobResult) (answered, expected int, ok bool)
	// share judges a pull by the same share as its run does, over what is stored and the runs of the day.
	share func(ctx context.Context, day contracts.Day, subject string, runs []store.Run) (answered, expected int,
		met bool, err error)
	// final says the run of the item asked all it may: it is not tried again.
	final func(workitem.Key, contracts.TypedError) bool
	// noValueDone says a run that found nothing to ask ends its item.
	noValueDone bool
}

// judge are the facts of an item whose run did not bring it. A run the process cut counts no try.
func (o *optionRules) judge(ctx context.Context, key workitem.Key, res contracts.JobResult, cut bool, facts workitem.Facts,
) workitem.Facts {
	if o.noValueDone && !cut && res.Err != nil && res.Err.Kind() == contracts.NoValue {
		facts.HasValue = true
		return facts
	}
	facts.Outcome, facts.Reply = outcomeOfRun(res, cut)
	if cut {
		return facts
	}
	facts.Outcome = workitem.OutcomeFailed
	if o.missing != nil {
		if a, e, ok := o.missing(ctx, key, res); ok {
			facts.Reply = strings.TrimSuffix(missingText(a, e)+"; "+facts.Reply, "; ")
		}
	}
	if o.final != nil && o.final(key, res.Err) {
		facts.Waits = []time.Duration{}
	}
	return facts
}

// missingText says what a stock under its share lacks and has.
func missingText(answered, expected int) string {
	return fmt.Sprintf(strings.TrimSpace(optionMissingText), expected-answered, answered, expected)
}

// saying puts what is missing before the reason an item is given up with.
func (o *optionRules) saying(ctx context.Context, key workitem.Key, reason string) string {
	lead, _, _ := strings.Cut(optionMissingText, "%d")
	if o.missing == nil || strings.Contains(reason, lead) {
		return reason
	}
	if a, e, ok := o.missing(ctx, key, contracts.JobResult{}); ok {
		return missingText(a, e) + "; " + reason
	}
	return reason
}

// runFacts are the facts of an item after its run: has says its data is stored.
func (s *daySet) runFacts(ctx context.Context, it workitem.Item, res contracts.JobResult, cut bool, now time.Time,
	has bool,
) workitem.Facts {
	facts := workitem.Facts{Now: now, Waits: s.waits, Cutoff: s.cutoff(it.Day, it.SubjectKey),
		HasValue: has || (s.ranIsDone && !cut && res.Err == nil)}
	if facts.HasValue {
		return facts
	}
	if s.option != nil {
		return s.option.judge(ctx, it.Key, res, cut, facts)
	}
	facts.Outcome, facts.Reply = outcomeOfRun(res, cut)
	// An outage of an HTTP source counts no try for the jobs that pause on it.
	if s.source != "" && sourceDown(res.Err) {
		facts.Outcome = workitem.OutcomeSourceDown
	}
	// An answer without the data is "not ready yet", tried again as any failure.
	switch {
	case facts.Outcome != workitem.OutcomeNoData:
	case s.noneSettles:
		// The rules confirm a "none" only past a later value; a publication source means what it says.
		facts.HasLaterValue = true
	default:
		facts.Outcome, facts.Reply = workitem.OutcomeFailed, strings.TrimSpace("not ready: no data of the day "+facts.Reply)
	}
	return facts
}

// optionSet is the set of an option job, false for any other job.
func (l *workLedger) optionSet(ctx context.Context, job contracts.Job) (*daySet, bool, error) {
	o, ok := optionJobs[job.ID()]
	if !ok {
		return nil, false, nil
	}
	rules := runner.RulesOf(job)
	if !rules.Scheduled || rules.Calendar == "" || rules.RunBound == 0 {
		return nil, false, nil // a stand-in without a slot and a run bound has no window to keep items of
	}
	name := marketZone
	if rules.Calendar == instrumentclass.CalendarJP {
		name = "Asia/Tokyo"
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return nil, false, fmt.Errorf("zone of %s: %w", job.ID(), err)
	}
	r := &optionRules{}
	set := &daySet{job: job.ID(), dataset: o.dataset, calendar: rules.Calendar, anchor: rules.Anchor,
		offset: rules.Offset, zone: zone, todayOnly: true, endsWithDay: true, ranIsDone: true, plan: job.Plan, option: r,
		obtained: func(context.Context, contracts.Day, string) (bool, error) { return false, nil }}
	switch o.kind {
	case optionPull:
		if !l.pullSet(set, job) {
			return nil, false, nil
		}
	case optionClose:
		// The set outlives the start that builds it.
		l.closeRules(context.WithoutCancel(ctx), set, job)
	case optionQuote:
		if !quoteRules(set, job) {
			return nil, false, nil
		}
	case optionAux:
		set.waits, r.noValueDone = snapshotWaits, true
	}
	return set, true, nil
}

// pullSet makes set the set of the open pull, false when the job cannot be pulled stock by stock.
func (l *workLedger) pullSet(set *daySet, job contracts.Job) bool {
	p, ok := job.(stockPuller)
	live, isLive := job.(runner.Live)
	if !ok || !isLive {
		return false
	}
	pj := newStockPullJob(job, p)
	set.runs = pj
	l.pullRules(set, pj, live)
	if after := runner.RulesOf(job).After; len(after) > 0 {
		set.after = after[0]
	}
	return true
}

// closeRules are the rules of a close pull: until the session close.
func (l *workLedger) closeRules(ctx context.Context, set *daySet, job contracts.Job) {
	set.waits = closeWaits
	r := set.option
	r.until = func(day contracts.Day, _ string) time.Time {
		// The calendar is read from the stored sessions; without one the item ends with its day.
		sess, err := l.read.session(ctx, set.calendar, day)
		if err != nil || !sess.IsSession {
			return time.Time{}
		}
		return sess.CloseAt
	}
	var mu sync.Mutex
	last := map[workitem.Key][2]int{}
	r.missing = func(_ context.Context, key workitem.Key, res contracts.JobResult) (int, int, bool) {
		mu.Lock()
		defer mu.Unlock()
		var short interface{ Missing() int }
		if res.Err != nil && errors.As(res.Err, &short) {
			last[key] = [2]int{res.Returned - short.Missing(), res.Returned}
		}
		n, ok := last[key]
		return n[0], n[1], ok
	}
	r.share = func(ctx context.Context, day contracts.Day, subject string, runs []store.Run) (int, int, bool, error) {
		asked, answered := 0, 0
		// Without a run nothing was stored of the day.
		if len(runs) == 0 {
			return 0, 0, false, nil
		}
		for _, run := range runs {
			asked, answered = max(asked, run.ReturnedN), max(answered, run.UsableN)
		}
		if s, ok := job.(storedSharer); ok {
			return s.StoredShare(ctx, day, subject, asked, answered)
		}
		return answered, asked, answered > 0 && answered >= asked, nil
	}
	r.final = func(_ workitem.Key, err contracts.TypedError) bool {
		var short interface{ Missing() int }
		return err != nil && errors.As(err, &short) && err.Kind() == contracts.Permanent
	}
	r.noValueDone = true
}

// quoteRules are the rules of quote_snapshot: the window of each slot; false when the job has none.
func quoteRules(set *daySet, job contracts.Job) bool {
	w, ok := job.(interface {
		SlotWindow(day, slot string) (from, until time.Time, ok bool)
	})
	if !ok {
		return false
	}
	set.waits = quoteWaits
	set.option.due = func(day contracts.Day, slot string) (time.Time, bool) {
		from, _, ok := w.SlotWindow(string(day), slot)
		return from, ok
	}
	set.option.until = func(day contracts.Day, slot string) time.Time {
		_, until, ok := w.SlotWindow(string(day), slot)
		if !ok {
			return time.Time{}
		}
		return until
	}
	return true
}

// pullRules are the rules of the open pull: a stock is obtained when its stored rows reach the answered share.
func (l *workLedger) pullRules(set *daySet, job *stockPullJob, live runner.Live) {
	set.waits, set.batch, set.ranIsDone, set.plan = pullWaits, true, false, job.Plan
	stateOf := func(ctx context.Context, day contracts.Day, symbol string) (optionopen.StockState, bool, error) {
		states, err := job.pull.Stocks(ctx, day)
		i := slices.IndexFunc(states, func(s optionopen.StockState) bool { return s.Symbol == symbol })
		if err != nil || i < 0 {
			return optionopen.StockState{}, false, err
		}
		return states[i], true, nil
	}
	set.obtained = func(ctx context.Context, day contracts.Day, symbol string) (bool, error) {
		s, ok, err := stateOf(ctx, day, symbol)
		if err == nil && !ok {
			// The last run left the stock without an expected contract.
			ran, found := job.ran(day, symbol)
			return found && ran.Done, nil
		}
		return ok && s.Done, err
	}
	set.option.until = func(day contracts.Day, _ string) time.Time {
		until, _ := live.LiveUntil(string(day), "")
		return until
	}
	set.option.missing = func(ctx context.Context, key workitem.Key, _ contracts.JobResult) (int, int, bool) {
		s, ok, err := stateOf(ctx, key.Day, key.SubjectKey)
		if err != nil || !ok {
			return 0, 0, false
		}
		return s.Answered, s.Expected, true
	}
	set.option.share = func(ctx context.Context, day contracts.Day, symbol string, _ []store.Run) (int, int, bool, error) {
		s, ok, err := stateOf(ctx, day, symbol)
		return s.Answered, s.Expected, ok && s.Done, err
	}
	set.option.final = func(key workitem.Key, err contracts.TypedError) bool {
		s, ok := job.ran(key.Day, key.SubjectKey)
		return err == nil && ok && !s.Done && !s.Waiting
	}
}

// storedSharer is the close pull, which judges a stock by its stored rows.
type storedSharer interface {
	StoredShare(ctx context.Context, day contracts.Day, symbol string, asked, answered int) (gotAnswered, expected int,
		met bool, err error)
}

// stockPuller is the part of the open pull the ledger reads and runs stock by stock.
type stockPuller interface {
	Stocks(ctx context.Context, day contracts.Day) ([]optionopen.StockState, error)
	RunStocks(ctx context.Context, day contracts.Day, symbols []string) (contracts.JobResult, []optionopen.StockState)
}

// stockPullJob is the open pull with a key for each stock of the plan in place of a key for each batch.
type stockPullJob struct {
	contracts.Job
	pull    stockPuller
	dataset string

	mu sync.Mutex
	// last is the state of each stock after its last run, by day and symbol.
	last map[string]optionopen.StockState
}

func newStockPullJob(job contracts.Job, p stockPuller) *stockPullJob {
	return &stockPullJob{Job: job, pull: p, dataset: optionJobs[job.ID()].dataset,
		last: map[string]optionopen.StockState{}}
}

// Rules are the rules of the pull.
func (j *stockPullJob) Rules() runner.JobRules { return runner.RulesOf(j.Job) }

// Plan returns one key for each stock of the plan of day with a contract to ask.
func (j *stockPullJob) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	states, err := j.pull.Stocks(ctx, day)
	if err != nil || len(states) == 0 {
		return nil, "", err
	}
	keys := make([]contracts.ExpectedKey, len(states))
	names := make([]string, len(states))
	for i, s := range states {
		keys[i] = contracts.ExpectedKey{DatasetID: j.dataset, SubjectKey: s.Symbol}
		names[i] = s.Symbol
	}
	return keys, strings.Join(names, ","), nil
}

// Run pulls the stocks of the keys.
func (j *stockPullJob) Run(ctx context.Context, day contracts.Day, keys []contracts.ExpectedKey) contracts.JobResult {
	symbols := make([]string, len(keys))
	for i, k := range keys {
		symbols[i] = k.SubjectKey
	}
	res, states := j.pull.RunStocks(ctx, day, symbols)
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, s := range symbols {
		delete(j.last, string(day)+"|"+s)
	}
	for _, s := range states {
		j.last[string(day)+"|"+s.Symbol] = s
	}
	return res
}

func (j *stockPullJob) ran(day contracts.Day, symbol string) (optionopen.StockState, bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	s, ok := j.last[string(day)+"|"+symbol]
	return s, ok
}

// noteStarted records the items this process has marked running; started says whether it did so for key.
func (l *workLedger) noteStarted(items []workitem.Item) {
	l.state.Lock()
	defer l.state.Unlock()
	if l.running == nil {
		l.running = map[workitem.Key]bool{}
	}
	for _, it := range items {
		l.running[it.Key] = true
	}
}

func (l *workLedger) started(key workitem.Key) bool {
	l.state.Lock()
	defer l.state.Unlock()
	return l.running[key]
}
