package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

// What the work ledger (work_ledger.go) reads: the stored days, the marks of the run ledger and the session calendar.

// ledgerReader reads the stored days and the session calendar.
type ledgerReader struct {
	obs observation.Store
	cal clock.Calendar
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
		days, err := p.days(ctx, viewSpan{dataset, completeness.ObservationDay(from), completeness.ObservationDay(to)})
		if err != nil {
			return nil, err
		}
		for subject, d := range days {
			out[subject] = append(out[subject], d...)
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

type sharedViewsKey struct{}

// withSharedViews returns ctx under which each range of stored days is read once; a context that has them stays.
func withSharedViews(ctx context.Context) context.Context {
	if _, ok := ctx.Value(sharedViewsKey{}).(*viewCache); ok {
		return ctx
	}
	return context.WithValue(ctx, sharedViewsKey{}, &viewCache{rows: map[viewSpan]*viewRows{}})
}

type viewCache struct {
	mu sync.Mutex
	sharedViews
}

// noteWritten says that a run has stored data of the subject.
func noteWritten(ctx context.Context, subject string) {
	c, ok := ctx.Value(sharedViewsKey{}).(*viewCache)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, r := range c.rows {
		r.written[subject] = true
	}
}

// days are the days with a valid value of the range, by subject. The maps returned are the caller's to read only.
func (p *ledgerReader) days(ctx context.Context, span viewSpan) (map[string][]contracts.Day, error) {
	c, ok := ctx.Value(sharedViewsKey{}).(*viewCache)
	if !ok {
		return p.viewDays(ctx, span, "")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.rows[span]
	if r == nil {
		days, err := p.viewDays(ctx, span, "")
		if err != nil {
			return nil, err
		}
		r = &viewRows{days: days, written: map[string]bool{}}
		c.rows[span] = r
	}
	for subject := range r.written {
		days, err := p.viewDays(ctx, span, subject)
		if err != nil {
			return nil, err
		}
		r.days[subject] = days[subject]
		delete(r.written, subject)
	}
	return maps.Clone(r.days), nil
}

func (p *ledgerReader) viewDays(ctx context.Context, span viewSpan, subject string) (map[string][]contracts.Day, error) {
	values, err := p.obs.View(ctx, span.dataset, subject, span.from, span.to)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", span.dataset, err)
	}
	out := map[string][]contracts.Day{}
	for _, v := range values {
		if completeness.DefaultValid(v) && (subject == "" || v.Key.Subject == subject) {
			out[v.Key.Subject] = append(out[v.Key.Subject], contracts.Day(v.Key.Day))
		}
	}
	return out, nil
}
