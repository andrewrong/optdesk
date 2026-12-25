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
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// What the work ledger (work_ledger.go) reads: the stored days, the marks of the run ledger and the session calendar.

// ledgerReader reads the stored days and the session calendar.
type ledgerReader struct {
	obs observation.Store
	cal clock.Calendar
}

// addConfirmed adds to valued the days of days that the ledger confirms have no value: marked no_value and not open
// (noValueOpen). The source answered them, so they are no gap and are not asked again. A set with contracts is left to
// its noValue view: its ledger days are the days of the runs, not of the values. The noValue view of another set holds
// only the rows stored without a value, so the ledger counts for it too.
func (h *consoleHost) addConfirmed(ctx context.Context, set workSet, days, valued map[string][]contracts.Day) error {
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

// expectedDays are the days up to to each subject should have: the days of its contract from the start of the
// contract, else the sessions of the calendar from first. today decides which days of a published set are due.
func (p *ledgerReader) expectedDays(ctx context.Context, set workSet, subjects []string, first, to, today contracts.Day,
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
func (p *ledgerReader) requestDay(ctx context.Context, set workSet, to contracts.Day) (contracts.Day, error) {
	if set.contracts == nil {
		return to, nil // the expected days are sessions
	}
	for i := range dayLookback {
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

// valued are the days of [from, to] the source has answered, ascending, by subject: those with a valid value and
// those stored as having none.
func (p *ledgerReader) valued(ctx context.Context, set workSet, from, to contracts.Day) (map[string][]contracts.Day, error) {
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

// session answers one day; a day the calendar holds no row for is no session.
func (p *ledgerReader) session(ctx context.Context, calendar string, day contracts.Day) (clock.Session, error) {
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
func (p *ledgerReader) sessions(ctx context.Context, calendar string, from, to contracts.Day) ([]contracts.Day, error) {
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

// dueDay is the newest session whose close is dueLag past, empty when there is none in the lookback.
func (p *ledgerReader) dueDay(ctx context.Context, calendar string, now time.Time) (contracts.Day, error) {
	d := addDays(contracts.Day(now.Format(time.DateOnly)), 1)
	for range dayLookback {
		s, err := p.session(ctx, calendar, d)
		if err != nil {
			return "", err
		}
		if s.IsSession && !now.Before(s.CloseAt.Add(dueLag)) {
			return d, nil
		}
		d = addDays(d, -1)
	}
	return "", nil
}

// nextClose is the first time after now that is dueLag after a close of the calendar.
func (p *ledgerReader) nextClose(ctx context.Context, calendar string, now time.Time) (time.Time, error) {
	d := addDays(contracts.Day(now.Format(time.DateOnly)), -1)
	for range dayLookback {
		s, err := p.session(ctx, calendar, d)
		if err != nil {
			return time.Time{}, err
		}
		if at := s.CloseAt.Add(dueLag); s.IsSession && at.After(now) {
			return at, nil
		}
		d = addDays(d, 1)
	}
	return now.Add(24 * time.Hour), nil // no session ahead: look again tomorrow
}

// utcDay is the UTC date of t.
func utcDay(t time.Time) contracts.Day { return contracts.Day(t.UTC().Format(time.DateOnly)) }

func addDays(d contracts.Day, n int) contracts.Day {
	return contracts.Day(completeness.ObservationDay(d).AddDays(n))
}
