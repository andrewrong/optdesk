package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/underlyingresolve"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the publication and latest-only jobs of the work ledger. Their items are
// one for each session and subject the job plans, due at the slot of the job; a run without an error ends them, also
// when the source published nothing. A publication job keeps the items of past days; a latest-only job has those of
// today only, tried three times and given up when the day ends.

// publishedJob is what the ledger knows of a publication or latest-only job, by base id.
type publishedJob struct {
	dataset string
	// latest says only the newest state matters: no item for a past day.
	latest bool
	// batch says one run of the job serves every subject, so its items are run together.
	batch bool
	// capped says a run of the job takes only so many of what is due: the first plan at or after the slot is the day's,
	// so that names settled by it do not make room for more.
	capped bool
	// source names what the job asks: while it cannot be reached no item of it runs. Empty: the source of the market
	// of the instance (marketSources).
	source string
}

// The sources of the jobs.
const (
	sourceSEC      = "sec"
	sourceFRED     = "fred"
	sourceGateway  = "gateway"
	sourceCalendar = "pyside_calendar"
)

// marketSources are the sources of the instances of a job whose markets ask different ones.
var marketSources = map[string]string{jobEarningsRefresh: "alphavantage", jobEarningsRefresh + "_jp": "jquants"}

// sourcePause is how long no item of a source that cannot be reached runs; then one run tries it again.
const sourcePause = time.Hour

// pullItems ends the ledger dataset of the pulls of the company facts: the items of obs.fundamental_fact itself say
// whether the facts are there for the figures that read them (work_facts.go).
const pullItems = ".pull"

var publishedJobs = map[string]publishedJob{
	jobFundamentals:      {dataset: "obs.fundamental_fact" + pullItems, source: sourceSEC},
	jobMasterFilings:     {dataset: "masters.filing", source: sourceSEC},
	jobMacroEvents:       {dataset: "obs.macro_event", source: sourceFRED},
	jobEarningsRefresh:   {dataset: "obs.earnings_date", latest: true, batch: true},
	jobDividendCapture:   {dataset: "obs.dividend_expectation", latest: true, batch: true, source: sourceGateway},
	"calendar_refresh":   {dataset: "master.session_day", latest: true, batch: true, source: sourceCalendar},
	jobCalendarHoursUS:   {dataset: "master.session_hours_notice", latest: true, source: sourceGateway},
	jobCalendarHoursJP:   {dataset: "master.session_hours_notice", latest: true, source: sourceGateway},
	jobUnderlyingResolve: {dataset: underlyingresolve.DatasetID, latest: true, capped: true, source: sourceGateway},
}

// publishedSet is the set of a publication job, false for any other job.
func publishedSet(job contracts.Job) (*daySet, bool, error) {
	p, ok := publishedJobs[baseIDOf(job.ID())]
	if !ok {
		return nil, false, nil
	}
	rules := runner.RulesOf(job)
	if !rules.Scheduled || rules.Calendar == "" || rules.Zone == "" {
		return nil, false, nil // a stand-in without a slot has no day to keep items of
	}
	zone, err := time.LoadLocation(rules.Zone)
	if err != nil {
		return nil, false, fmt.Errorf("zone of %s: %w", job.ID(), err)
	}
	set := &daySet{job: job.ID(), dataset: p.dataset, calendar: rules.Calendar, anchor: rules.Anchor, offset: rules.Offset,
		zone: zone, ranIsDone: true, noneSettles: !p.latest, plan: job.Plan, batch: p.batch, capped: p.capped,
		obtained: func(context.Context, contracts.Day, string) (bool, error) { return false, nil }}
	if set.source = p.source; set.source == "" {
		set.source = marketSources[job.ID()]
	}
	if p.latest {
		set.todayOnly, set.endsWithDay, set.waits = true, true, snapshotWaits
	}
	return set, true, nil
}

// slot is the time the items of the session of day are due.
func (s *daySet) slot(sess clock.Session, day contracts.Day) time.Time {
	switch s.anchor {
	case "session_open":
		return sess.OpenAt.Add(s.offset)
	case "time":
		t, err := time.ParseInLocation(time.DateOnly, string(day), s.zone)
		if err == nil {
			return t.Add(s.offset)
		}
	}
	return sess.CloseAt.Add(s.offset)
}

// dueOf is the time the item of the session of day and subject is due.
func (s *daySet) dueOf(sess clock.Session, day contracts.Day, subject string) time.Time {
	if s.option != nil && s.option.due != nil {
		if at, ok := s.option.due(day, subject); ok {
			return at
		}
	}
	return s.slot(sess, day)
}

// planKeep is how long the plan of today is used before the job is asked again: a plan of a listed job reads the list
// and keeps the job it built. The plan of a day that is over does not change.
const planKeep = time.Hour

// dayPlan is what a job last planned for a day.
type dayPlan struct {
	subjects []string
	at       time.Time
}

type plannedDay struct {
	job string
	day contracts.Day
}

// plannedDataset holds, for a capped job, one done item a day with the subjects of the day in its reply.
const plannedDataset = "ledger.planned"

// subjectsOn are the subjects of the items of day.
func (l *workLedger) subjectsOn(ctx context.Context, s *daySet, day contracts.Day) ([]string, error) {
	if s.plan == nil {
		return s.subjects, nil
	}
	if !s.capped {
		return l.plannedOn(ctx, s, day)
	}
	key := workitem.Key{DatasetID: plannedDataset, SubjectKey: s.job, Day: day}
	it, found, err := l.items.Get(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("read the subjects of %s: %w", s.job, err)
	}
	if found {
		return strings.Split(it.SourceReply, "\n"), nil
	}
	subjects, err := l.plannedOn(ctx, s, day)
	if err != nil || len(subjects) == 0 {
		return subjects, err
	}
	sess, err := l.read.session(ctx, s.calendar, day)
	if err != nil || !sess.IsSession || l.host.clk.Now().Before(s.slot(sess, day)) {
		return subjects, err
	}
	mark := workitem.Item{Key: key, State: workitem.StateDone, SourceReply: strings.Join(subjects, "\n")}
	if _, err := l.items.Insert(ctx, []workitem.Item{mark}); err != nil {
		return nil, fmt.Errorf("keep the subjects of %s: %w", s.job, err)
	}
	return subjects, nil
}

// plannedOn are the subjects the job plans for day, from the kept plan while it holds.
func (l *workLedger) plannedOn(ctx context.Context, s *daySet, day contracts.Day) ([]string, error) {
	now := l.host.clk.Now()
	l.state.Lock()
	p, ok := l.planned[plannedDay{s.job, day}]
	l.state.Unlock()
	if ok && (day < contracts.Day(now.In(s.zone).Format(time.DateOnly)) || now.Sub(p.at) < planKeep) {
		return p.subjects, nil
	}
	keys, _, err := s.plan(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("plan %s: %w", s.job, err)
	}
	// An option plan may be stored any moment before the pull: an empty one is not kept.
	if s.option != nil && len(keys) == 0 {
		return nil, nil
	}
	return l.notePlan(s, day, keys), nil
}

// notePlan keeps the subjects of the keys the job planned for day.
func (l *workLedger) notePlan(s *daySet, day contracts.Day, keys []contracts.ExpectedKey) []string {
	subjects := make([]string, 0, len(keys))
	for _, k := range keys {
		subjects = append(subjects, k.SubjectKey)
	}
	now := l.host.clk.Now()
	oldest := addDays(contracts.Day(now.In(s.zone).Format(time.DateOnly)), -dayLookback)
	l.state.Lock()
	defer l.state.Unlock()
	if l.planned == nil {
		l.planned = map[plannedDay]dayPlan{}
	}
	maps.DeleteFunc(l.planned, func(k plannedDay, _ dayPlan) bool { return k.job == s.job && k.day < oldest })
	l.planned[plannedDay{s.job, day}] = dayPlan{subjects: subjects, at: now}
	return subjects
}

// Plan is the plan of the job; the ledger keeps it, so that a new name the runner plans has its item.
func (g dayGate) Plan(ctx context.Context, day contracts.Day) ([]contracts.ExpectedKey, string, error) {
	keys, hash, err := g.Job.Plan(ctx, day)
	if err == nil && g.set.plan != nil {
		g.ledger.notePlan(g.set, day, keys)
	}
	return keys, hash, err
}

// setFor is the set of an account, publication or option job, false for any other job.
func (l *workLedger) setFor(ctx context.Context, job contracts.Job) (*daySet, bool, error) {
	if set, ok, err := l.optionSet(ctx, job); ok || err != nil {
		return set, ok, err
	}
	if set, ok, err := publishedSet(job); ok || err != nil {
		return set, ok, err
	}
	return l.daySetFor(ctx, job)
}

// pauseSource holds back every item of the source for sourcePause after a run that could not reach it. The items keep
// their counts.
func (l *workLedger) pauseSource(source string, err error) {
	if source == "" || !sourceDown(err) {
		return
	}
	until := l.host.clk.Now().UTC().Add(sourcePause)
	l.state.Lock()
	if l.paused == nil {
		l.paused = map[string]time.Time{}
	}
	l.paused[source] = until
	l.state.Unlock()
	l.wakeAt(until)
}

// pausedUntil is the end of the pause of the source, zero when it has none.
func (l *workLedger) pausedUntil(source string) time.Time {
	l.state.Lock()
	defer l.state.Unlock()
	if until := l.paused[source]; l.host.clk.Now().Before(until) {
		return until
	}
	return time.Time{}
}

// sourceDown reports that err says its source cannot be reached at all: a disconnected gateway, or an outage of an
// HTTP source.
func sourceDown(err error) bool {
	if down, ok := errors.AsType[sourceDownError](err); ok && down.SourceDown() {
		return true
	}
	out, ok := errors.AsType[interface {
		error
		Unreachable() bool
	}](err)
	return ok && out.Unreachable()
}

// adopt stores a done item for each subject whose run of day ended without an error before the ledger kept the job, so
// that nothing fetched already is fetched again. The run records say so also when the source published nothing.
func (l *workLedger) adopt(ctx context.Context, s *daySet, day contracts.Day) error {
	// A pull is taken over by the share of its stocks, as a day of the history is.
	if s.option != nil && s.option.share != nil {
		return l.recordDay(ctx, s, day, l.host.clk.Now().UTC())
	}
	runs, err := l.host.ledger.Runs(ctx, day)
	if err != nil {
		return fmt.Errorf("read the runs of %s on %s: %w", s.job, day, err)
	}
	subjects, err := l.subjectsOn(ctx, s, day)
	if err != nil {
		return err
	}
	var items []workitem.Item
	for _, r := range runs {
		if r.Status == store.RunDone && r.ErrorCode == "" && (r.Key.DatasetID == s.viewDataset() || r.Key.DatasetID == s.dataset) &&
			slices.Contains(subjects, r.Key.SubjectKey) {
			key := workitem.Key{DatasetID: s.dataset, SubjectKey: r.Key.SubjectKey, Day: day}
			items = append(items, workitem.Item{Key: key, State: workitem.StateDone})
		}
	}
	if _, err := l.items.Insert(ctx, items); err != nil {
		return fmt.Errorf("adopt the items of %s: %w", s.job, err)
	}
	return nil
}
