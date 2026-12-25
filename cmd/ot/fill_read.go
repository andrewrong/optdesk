package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// What the fill pass (fill_pass.go) reads: the progress rows, the stored days and the session calendar.

// addConfirmed adds to valued the days of days that the ledger confirms have no value: marked no_value and not open
// (noValueOpen). The source answered them, so they are no gap and are not asked again. A set with contracts is left to
// its noValue view: its ledger days are the days of the runs, not of the values. The noValue view of another set holds
// only the rows stored without a value, so the ledger counts for it too.
func (h *consoleHost) addConfirmed(ctx context.Context, set fillSet, days, valued map[string][]contracts.Day) error {
	if set.contracts != nil || h.ledger == nil {
		return nil
	}
	lacking := map[contracts.Day][]string{}
	for subject, expected := range days {
		for _, d := range expected {
			if _, found := slices.BinarySearch(valued[subject], d); !found {
				lacking[d] = append(lacking[d], subject)
			}
		}
	}
	for _, day := range slices.Sorted(maps.Keys(lacking)) {
		present, err := h.ledger.Present(ctx, day)
		if err != nil {
			return fmt.Errorf("read the marks of %s: %w", day, err)
		}
		var runs []store.Run
		for _, subject := range lacking[day] {
			k := contracts.ExpectedKey{DatasetID: set.dataset, SubjectKey: subject}
			if present[k] != store.StatusNoValue {
				continue
			}
			if runs == nil {
				if runs, err = h.ledger.Runs(ctx, day); err != nil {
					return fmt.Errorf("read the runs of %s: %w", day, err)
				}
			}
			if !noValueOpen(newestRunOf(runs, k)) {
				i, _ := slices.BinarySearch(valued[subject], day)
				valued[subject] = slices.Insert(valued[subject], i, day)
			}
		}
	}
	return nil
}

// fillState is what one pass reads of a set.
type fillState struct {
	rows   map[string]fillprogress.Progress
	valued map[string][]contracts.Day
	days   map[string][]contracts.Day // the days a subject is expected to have, up to the due day
	start  map[string]contracts.Day   // the first expected day of a subject
}

// expected are the days of the subject from its start up to the due day.
func (s fillState) expected(subject string) []contracts.Day {
	i, _ := slices.BinarySearch(s.days[subject], s.start[subject])
	return s.days[subject][i:]
}

// expectedAll is expected of each of the subjects.
func (s fillState) expectedAll(subjects []string) map[string][]contracts.Day {
	out := map[string][]contracts.Day{}
	for _, subject := range subjects {
		out[subject] = s.expected(subject)
	}
	return out
}

// load reads the progress rows of the subjects, the days that have a value and the expected days up to due.
func (p *fillPass) load(ctx context.Context, set fillSet, subjects []string, due, today contracts.Day) (st fillState, err error) {
	if st.rows, err = p.rows(ctx, set, subjects); err != nil {
		return st, err
	}
	if st.valued, err = p.valued(ctx, set, fillReadFrom(st.rows, due), due); err != nil {
		return st, err
	}
	// The days of a contract do not depend on where the subjects start; the sessions of a calendar do.
	if set.contracts != nil {
		if st.days, err = p.expectedDays(ctx, set, subjects, "", due, today); err != nil {
			return st, err
		}
	}
	st.start = map[string]contracts.Day{}
	first := due
	for _, subject := range subjects {
		start := startOf(st.rows[subject], st.valued[subject])
		if start == "" {
			// No data: ask for the newest expected day only. The job pulls its whole first window for a subject without
			// data.
			start = due
			if days := st.days[subject]; len(days) > 0 {
				start = days[len(days)-1]
			}
		}
		st.start[subject] = start
		first = min(first, start)
	}
	if set.contracts == nil {
		if st.days, err = p.expectedDays(ctx, set, subjects, first, due, today); err != nil {
			return st, err
		}
	}
	return st, nil
}

// expectedDays are the days up to to each subject should have: the days of its contract from the start of the
// contract, else the sessions of the calendar from first. today decides which days of a published set are due.
func (p *fillPass) expectedDays(ctx context.Context, set fillSet, subjects []string, first, to, today contracts.Day,
) (map[string][]contracts.Day, error) {
	out := map[string][]contracts.Day{}
	if set.contracts == nil {
		sessions, err := p.sessions(ctx, set.calendar, first, to)
		for _, subject := range subjects {
			out[subject] = sessions
		}
		return out, err
	}
	for _, c := range set.contracts {
		if len(c.Expected.Subjects) == 0 {
			continue
		}
		// The subjects of a contract share their days, so they are worked out once, for the first of them.
		one := c
		one.Expected.Subjects = c.Expected.Subjects[:1]
		var days []contracts.Day
		for _, k := range completeness.ExpectedKeys(one, completeness.ObservationDay(to)) {
			if set.published && c.Deadline(k.Day) >= completeness.ObservationDay(today) {
				continue // the value may still be on its way
			}
			days = append(days, contracts.Day(k.Day))
		}
		for _, s := range c.Expected.Subjects {
			out[s.ID] = days
		}
	}
	return out, nil
}

// requestDay is the day of the request for a range that ends on to: to itself when the calendar has a session that
// day, else the next one, because no job is planned on a day without a session. The job fetches back from it.
func (p *fillPass) requestDay(ctx context.Context, set fillSet, to contracts.Day) (contracts.Day, error) {
	if set.contracts == nil {
		return to, nil // the expected days are sessions
	}
	for i := range fillLookback {
		d := addDays(to, i)
		s, err := p.session(ctx, set.calendar, d)
		if err != nil {
			return "", err
		}
		if s.IsSession {
			return d, nil
		}
	}
	return to, nil
}

// rows reads the progress of the subjects; a subject without a row has an empty one.
func (p *fillPass) rows(ctx context.Context, set fillSet, subjects []string) (map[string]fillprogress.Progress, error) {
	stored, err := p.store.List(ctx, set.dataset)
	if err != nil {
		return nil, fmt.Errorf("read the fill progress of %s: %w", set.dataset, err)
	}
	out := map[string]fillprogress.Progress{}
	for _, subject := range subjects {
		out[subject] = fillprogress.Progress{DatasetID: set.dataset, SubjectKey: subject}
	}
	for _, row := range stored {
		if _, ok := out[row.SubjectKey]; ok {
			out[row.SubjectKey] = row
		}
	}
	return out, nil
}

// valued are the days of [from, to] the source has answered, ascending, by subject: those with a valid value and
// those stored as having none.
func (p *fillPass) valued(ctx context.Context, set fillSet, from, to contracts.Day) (map[string][]contracts.Day, error) {
	out := map[string][]contracts.Day{}
	for _, dataset := range []string{set.viewName(), set.noValue} {
		if dataset == "" {
			continue
		}
		values, err := p.obs.View(ctx, dataset, "", completeness.ObservationDay(from), completeness.ObservationDay(to))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", dataset, err)
		}
		for _, v := range values {
			if completeness.DefaultValid(v) {
				out[v.Key.Subject] = append(out[v.Key.Subject], contracts.Day(v.Key.Day))
			}
		}
	}
	for subject, days := range out {
		slices.Sort(days)
		out[subject] = slices.Compact(days)
	}
	return out, nil
}

// fillReadFrom is the first day whose rows the pass needs: the earliest day after the progress of any of the rows, and
// all rows for a subject whose first day is not known yet.
func fillReadFrom(rows map[string]fillprogress.Progress, due contracts.Day) contracts.Day {
	from := due
	for _, row := range rows {
		switch {
		case row.DoneThrough != "":
			from = min(from, addDays(row.DoneThrough, 1))
		case row.StartDay != "":
			from = min(from, row.StartDay)
		default:
			return fillEpoch
		}
	}
	return from
}

// startOf is the first day a subject is looked at: after its progress, else from the first day it is known by.
func startOf(row fillprogress.Progress, valued []contracts.Day) contracts.Day {
	if row.DoneThrough != "" {
		return addDays(row.DoneThrough, 1)
	}
	if row.StartDay != "" {
		return row.StartDay
	}
	start := row.GapFrom
	if len(valued) > 0 && (start == "" || valued[0] < start) {
		start = valued[0]
	}
	return start
}

// session answers one day; a day the calendar holds no row for is no session.
func (p *fillPass) session(ctx context.Context, calendar string, day contracts.Day) (clock.Session, error) {
	s, err := p.cal.Session(ctx, calendar, day)
	var te contracts.TypedError
	if errors.As(err, &te) && te.Kind() == contracts.UnknownCalendar {
		return clock.Session{}, nil
	}
	if err != nil {
		return clock.Session{}, fmt.Errorf("session of %s on %s: %w", calendar, day, err)
	}
	return s, nil
}

// sessions are the session days of [from, to].
func (p *fillPass) sessions(ctx context.Context, calendar string, from, to contracts.Day) ([]contracts.Day, error) {
	var out []contracts.Day
	for d := from; d <= to; d = addDays(d, 1) {
		s, err := p.session(ctx, calendar, d)
		if err != nil {
			return nil, err
		}
		if s.IsSession {
			out = append(out, d)
		}
	}
	return out, nil
}

// dueDay is the newest session whose close is fillLag past, empty when there is none in the lookback.
func (p *fillPass) dueDay(ctx context.Context, calendar string, now time.Time) (contracts.Day, error) {
	d := addDays(contracts.Day(now.Format(time.DateOnly)), 1)
	for range fillLookback {
		s, err := p.session(ctx, calendar, d)
		if err != nil {
			return "", err
		}
		if s.IsSession && !now.Before(s.CloseAt.Add(fillLag)) {
			return d, nil
		}
		d = addDays(d, -1)
	}
	return "", nil
}

// nextClose is the first time after now that is fillLag after a close of the calendar.
func (p *fillPass) nextClose(ctx context.Context, calendar string, now time.Time) (time.Time, error) {
	d := addDays(contracts.Day(now.Format(time.DateOnly)), -1)
	for range fillLookback {
		s, err := p.session(ctx, calendar, d)
		if err != nil {
			return time.Time{}, err
		}
		if at := s.CloseAt.Add(fillLag); s.IsSession && at.After(now) {
			return at, nil
		}
		d = addDays(d, 1)
	}
	return now.Add(24 * time.Hour), nil // no session ahead: look again tomorrow
}

// utcDay is the UTC date of t.
func utcDay(t time.Time) contracts.Day { return contracts.Day(t.UTC().Format(time.DateOnly)) }
