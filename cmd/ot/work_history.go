package main

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"slices"
	"strings"
	"text/template"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/coverage"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: the history of the day sets. The days the data health page covers that
// have no item are recorded once from what is stored: nothing is pulled and nothing is said.

// codePermanent is the error code of a run that ended its key for good.
const codePermanent = "permanent"

var (
	//go:embed history_zh.tmpl
	historySource string
	historyText   = template.Must(template.New("history").Parse(historySource))
	// recordedMark starts the reply of every item given up by the record of the history.
	recordedMark = historyLine("mark", nil)
)

// historyLine is one of the replies of history_zh.tmpl.
func historyLine(name string, data any) string {
	var b strings.Builder
	if err := historyText.ExecuteTemplate(&b, name, data); err != nil {
		return name // the template is fixed: unreachable
	}
	return b.String()
}

// recordedItem says the item was given up by the record of the history.
func recordedItem(it workitem.Item) bool { return strings.HasPrefix(it.SourceReply, recordedMark) }

// recordHistory records, once in a process, the days of the set that the ledger has no other way to: the days before
// today of a set that asks for today only, and those before the start of any other. A day that cannot be read is
// logged and tried again at the next read of the set. The caller holds mu.
func (l *workLedger) recordHistory(ctx context.Context, s *daySet, start contracts.Day, now time.Time) {
	if l.recorded[s.job] {
		return
	}
	days, err := l.pageSessions(ctx, s, now)
	for _, d := range days {
		if !s.todayOnly && d >= start {
			continue
		}
		if dayErr := l.recordDay(ctx, s, d, now); dayErr != nil {
			err = dayErr
		}
	}
	if err != nil {
		l.host.workWarn("history of the work ledger not recorded", err)
		return
	}
	if l.recorded == nil {
		l.recorded = map[string]bool{}
	}
	l.recorded[s.job] = true
}

// pageSessions are the session days of the set from the first day the data health page shows up to today. The page
// starts at a session of New York, so a set of another calendar may have more of them or fewer.
func (l *workLedger) pageSessions(ctx context.Context, s *daySet, now time.Time) ([]contracts.Day, error) {
	zone, err := time.LoadLocation(marketZone)
	if err != nil {
		return nil, fmt.Errorf("zone %s: %w", marketZone, err)
	}
	// The day of the page, and as far back as it reads the calendar.
	pageDay := contracts.Day(now.In(zone).Format(time.DateOnly))
	us, err := l.read.sessions(ctx, calUS, addDays(pageDay, -coverage.LookbackDays), pageDay)
	if err != nil {
		return nil, err
	}
	first := data_health_page.FirstDay(us)
	if first == "" {
		return nil, nil
	}
	return l.read.sessions(ctx, s.calendar, first, contracts.Day(now.In(s.zone).Format(time.DateOnly)))
}

// recordDay adds the items of the session of day that are not stored: done when the stores hold what they are for,
// given up when their time is over and they do not. One still in its window is left to the ordinary pass.
func (l *workLedger) recordDay(ctx context.Context, s *daySet, day contracts.Day, now time.Time) error {
	sess, err := l.read.session(ctx, s.calendar, day)
	if err != nil || !sess.IsSession {
		return err
	}
	subjects, err := l.plannedThen(ctx, s, day)
	if err != nil {
		return err
	}
	runs, err := l.host.ledger.Runs(ctx, day)
	if err != nil {
		return fmt.Errorf("read the runs of %s on %s: %w", s.job, day, err)
	}
	runs = slices.DeleteFunc(slices.Clone(runs), func(r store.Run) bool {
		// An option set has the dataset of its runs: the view of obs.option_open.jp is that of the US pull.
		other := r.Key.DatasetID != s.dataset && (s.option != nil || r.Key.DatasetID != s.viewDataset())
		return r.Status == store.RunRunning || other
	})
	var items []workitem.Item
	for _, subject := range subjects {
		key := workitem.Key{DatasetID: s.dataset, SubjectKey: subject, Day: day}
		_, found, err := l.items.Get(ctx, key)
		if err != nil {
			return fmt.Errorf("read the work item of %s: %w", s.job, err)
		}
		if found {
			continue
		}
		it, ok, err := l.recordOf(ctx, s, key, runs, now)
		if err != nil {
			return fmt.Errorf("judge the history of %s on %s: %w", s.job, day, err)
		}
		if ok {
			items = append(items, it)
		}
	}
	if len(items) == 0 {
		return nil
	}
	if _, err := l.items.Insert(ctx, items); err != nil {
		return fmt.Errorf("record the history of %s: %w", s.job, err)
	}
	return nil
}

// plannedThen are the subjects of the plan of day: for a close pull the keys stored as expected then, and else, or
// when none were stored, what the job plans for the day.
func (l *workLedger) plannedThen(ctx context.Context, s *daySet, day contracts.Day) ([]string, error) {
	if s.option != nil && s.option.share != nil && !s.batch {
		keys, _, err := l.host.ledger.Expected(ctx, day)
		if err != nil {
			return nil, fmt.Errorf("read the plan of %s: %w", day, err)
		}
		var out []string
		for _, k := range keys {
			if k.DatasetID == s.viewDataset() {
				out = append(out, k.SubjectKey)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return l.subjectsOn(ctx, s, day)
}

// recordOf is the item of key as the stores and the runs of its day say it ended; false while it may still run.
func (l *workLedger) recordOf(ctx context.Context, s *daySet, key workitem.Key, runs []store.Run, now time.Time,
) (workitem.Item, bool, error) {
	var own []store.Run
	for _, r := range runs {
		if r.Key.SubjectKey == key.SubjectKey {
			own = append(own, r)
		}
	}
	answered, expected, met, err := l.storedState(ctx, s, key, own)
	if err != nil {
		return workitem.Item{}, false, err
	}
	if met {
		return workitem.Item{Key: key, State: workitem.StateDone}, true, nil
	}
	cut := s.cutoff(key.Day, key.SubjectKey)
	closed := key.Day < contracts.Day(now.In(s.zone).Format(time.DateOnly)) || (!cut.IsZero() && !now.Before(cut))
	final := expected > 0 && slices.ContainsFunc(own, func(r store.Run) bool { return r.ErrorCode == codePermanent })
	if !closed && !final {
		return workitem.Item{}, false, nil
	}
	// The runs of an open pull were stored by batch before it was kept by stock.
	ran := len(own) > 0 || answered > 0 || (s.batch && len(runs) > 0)
	return workitem.Item{Key: key, State: workitem.StateGivenUp, SourceReply: givenUpReply(answered, expected, ran, own)},
		true, nil
}

// storedState says whether the item of key is met by what is stored and by its runs own, and for a pull judged by its
// share how many contracts have an answer of how many.
func (l *workLedger) storedState(ctx context.Context, s *daySet, key workitem.Key, own []store.Run,
) (answered, expected int, met bool, err error) {
	ok := slices.ContainsFunc(own, func(r store.Run) bool { return r.ErrorCode == "" })
	if s.option != nil && s.option.share != nil {
		answered, expected, met, err = s.option.share(ctx, key.Day, key.SubjectKey, own)
		// A run that found nothing to ask ends its item.
		return answered, expected, met || (expected == 0 && ok), err
	}
	met, err = s.obtained(ctx, key.Day, key.SubjectKey)
	return 0, 0, met || (s.ranIsDone && ok), err
}

// givenUpReply says why the item is given up: what was received, the error of the last run, or that none ran.
func givenUpReply(answered, expected int, ran bool, own []store.Run) string {
	if expected > 0 && ran {
		return historyLine("short", map[string]int{"Answered": answered, "Expected": expected})
	}
	if len(own) > 0 {
		last := own[len(own)-1]
		if why := cmp.Or(last.ErrorLine, last.ErrorCode); why != "" {
			return historyLine("failed", why)
		}
	}
	return historyLine("never", nil)
}
