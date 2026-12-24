package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
)

// What the fill pass (fill_pass.go) reads: the progress rows, the stored days and the session calendar.

// fillState is what one pass reads of a set.
type fillState struct {
	rows     map[string]fillprogress.Progress
	valued   map[string][]contracts.Day
	sessions []contracts.Day
	start    map[string]contracts.Day // the first expected day of a subject
}

// expected are the sessions of the subject up to the due day.
func (s fillState) expected(subject string) []contracts.Day {
	i, _ := slices.BinarySearch(s.sessions, s.start[subject])
	return s.sessions[i:]
}

// load reads the progress rows of the subjects, the days that have a value and the sessions up to due.
func (p *fillPass) load(ctx context.Context, set fillSet, subjects []string, due contracts.Day) (st fillState, err error) {
	if st.rows, err = p.rows(ctx, set, subjects); err != nil {
		return st, err
	}
	if st.valued, err = p.valued(ctx, set.dataset, fillReadFrom(st.rows, due), due); err != nil {
		return st, err
	}
	st.start = map[string]contracts.Day{}
	first := due
	for _, subject := range subjects {
		start := startOf(st.rows[subject], st.valued[subject])
		if start == "" {
			// No data: ask for the due day only. The job pulls its whole first window for a subject without a bar.
			start = due
		}
		st.start[subject] = start
		first = min(first, start)
	}
	st.sessions, err = p.sessions(ctx, set.calendar, first, due)
	return st, err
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

// valued are the days of [from, to] that have a valid value, ascending, by subject.
func (p *fillPass) valued(ctx context.Context, dataset string, from, to contracts.Day) (map[string][]contracts.Day, error) {
	values, err := p.obs.View(ctx, dataset, "", completeness.ObservationDay(from), completeness.ObservationDay(to))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dataset, err)
	}
	out := map[string][]contracts.Day{}
	for _, v := range values {
		if completeness.DefaultValid(v) {
			out[v.Key.Subject] = append(out[v.Key.Subject], contracts.Day(v.Key.Day))
		}
	}
	for _, days := range out {
		slices.Sort(days)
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
