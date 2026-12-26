package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/design/scheduler.md: the ledger as the ticker's source of work. The due query asks for the items that
// are due and for nothing else; only the daily audit brings the ledger up to the stores.

// runByDue turns the passes over whole sets off: the ticker asks the ledger.
func (l *workLedger) runByDue() {
	l.state.Lock()
	defer l.state.Unlock()
	l.dueOnly = true
}

// byDue reports whether the ticker asks the ledger. A nil ledger is not asked.
func (l *workLedger) byDue() bool {
	if l == nil {
		return false
	}
	l.state.Lock()
	defer l.state.Unlock()
	return l.dueOnly
}

// NextDue is when the earliest item known is due, zero when none is. It reads memory only.
func (h *consoleHost) NextDue() time.Time {
	l := h.workOf()
	if l == nil {
		return time.Time{}
	}
	l.state.Lock()
	defer l.state.Unlock()
	return l.nextAt
}

// RunDue asks for the items that are due.
func (h *consoleHost) RunDue(ctx context.Context) error {
	l := h.workOf()
	if l == nil || h.post == nil {
		return nil
	}
	ctx, cancel := clockTimeout(ctx, h.clk, catchUpTimeout)
	defer cancel()
	// Set before the query, so that a wake during it is not lost.
	l.setNext(time.Time{})
	next, err := l.duePass(ctx)
	if err != nil {
		next = h.clk.Now().Add(catchUpEvery)
	}
	if !next.IsZero() {
		l.wakeAt(next)
	}
	return err
}

// Audit brings the ledger up to the stores once a day: what a trigger missed becomes a due item.
func (h *consoleHost) Audit(ctx context.Context) error {
	l := h.workOf()
	if l == nil || h.post == nil {
		return nil
	}
	ctx, cancel := clockTimeout(ctx, h.clk, catchUpTimeout)
	defer cancel()
	if err := l.auditDerived(ctx); err != nil {
		return err
	}
	_, err := l.pass(ctx)
	l.wakeAt(h.clk.Now())
	return err
}

// auditDerived adds the items of the derived jobs that yesterday's and today's slots should have added.
func (l *workLedger) auditDerived(ctx context.Context) error {
	l.forgetPlans()
	now := l.host.clk.Now().UTC()
	for _, s := range l.derivedSets() {
		for _, day := range []contracts.Day{addDays(utcDay(now), -1), utcDay(now)} {
			sess, err := l.read.session(ctx, s.calendar, day)
			if err != nil {
				return err
			}
			if !sess.IsSession || now.Before(s.slot.slot(sess, day)) {
				continue
			}
			keys, err := l.planOf(ctx, s.job, day)
			if err != nil {
				return err
			}
			l.mu.Lock()
			for _, k := range keys {
				if _, err = l.derivedItem(ctx, s, day, k.SubjectKey); err != nil {
					break
				}
			}
			l.mu.Unlock()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// duePass asks for the due items, by job and day. It returns the time of the earliest other one, zero when there is
// none.
func (l *workLedger) duePass(ctx context.Context) (time.Time, error) {
	ctx = withSharedViews(ctx)
	now := l.host.clk.Now().UTC()
	l.forgetPlans()
	l.mu.Lock()
	due, err := l.items.Due(ctx, now, openLimit)
	l.mu.Unlock()
	if err != nil {
		return time.Time{}, fmt.Errorf("read the due work items: %w", err)
	}
	var wants []workWant
	var errs []error
	if slices.ContainsFunc(due, computedItem) {
		computed, err := l.computeWants(ctx)
		wants, errs = append(wants, computed...), append(errs, err)
	}
	for _, it := range due {
		if computedItem(it) {
			continue
		}
		job, day, subject, err := l.requestOf(ctx, it, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if job == "" {
			continue
		}
		i := slices.IndexFunc(wants, func(w workWant) bool { return w.job == job && w.day == day })
		if i < 0 {
			wants = append(wants, workWant{job: job, day: day})
			i = len(wants) - 1
		}
		if !slices.Contains(wants[i].subjects, subject) {
			wants[i].subjects = append(wants[i].subjects, subject)
		}
	}
	for _, w := range wants {
		slices.Sort(w.subjects)
	}
	asked, left, err := l.send(ctx, wants)
	at, markErr := l.markAsked(ctx, asked)
	errs = append(errs, err, markErr)
	next, err := l.nextItem(ctx, now)
	errs = append(errs, err)
	next = earliest(next, at)
	if len(wants) > 0 || left {
		// A request that is queued or left out is looked at again.
		next = earliest(next, now.Add(catchUpEvery))
	}
	return next, errors.Join(errs...)
}

// nextItem is the earliest time after now of an open item, zero when there is none.
func (l *workLedger) nextItem(ctx context.Context, now time.Time) (time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	open, err := l.items.Due(ctx, farFuture, openLimit)
	if err != nil {
		return time.Time{}, fmt.Errorf("read the open work items: %w", err)
	}
	var next time.Time
	for _, it := range open {
		if it.NextTryAt.After(now) && it.NextTryAt.Before(waitingAt) {
			next = earliest(next, it.NextTryAt)
		}
	}
	return next, nil
}

// requestOf is the request that runs the due item: its job, day and subject. The job is empty when the item is not to
// be asked for: it waits for an input or another job, its source is paused, or no job has it any more.
func (l *workLedger) requestOf(ctx context.Context, it workitem.Item, now time.Time,
) (job string, day contracts.Day, subject string, err error) {
	if id, ok := strings.CutPrefix(it.DatasetID, derivedItems); ok {
		s, ok := l.derivedOf(id)
		if !ok {
			return "", "", "", nil
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		v, err := l.judgeDerived(ctx, s, it.Day, it.SubjectKey)
		if err != nil || !v.Run {
			return "", "", "", err
		}
		return id, it.Day, it.SubjectKey, nil
	}
	for _, s := range l.daySets() {
		if s.dataset != it.DatasetID {
			continue
		}
		subjects, err := l.subjectsOn(ctx, s, it.Day)
		if err != nil {
			return "", "", "", err
		}
		if !slices.Contains(subjects, it.SubjectKey) {
			continue
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		sess, err := l.read.session(ctx, s.calendar, it.Day)
		if err != nil {
			return "", "", "", err
		}
		v, err := l.judgeDay(ctx, s, it.Key, s.dueOf(sess, it.Day, it.SubjectKey).UTC(), now)
		if err != nil || !v.Run || !l.pausedUntil(s.source).IsZero() {
			return "", "", "", err
		}
		held, err := l.heldBack(ctx, s, it.Day, false)
		if err != nil || held {
			return "", "", "", err
		}
		return s.job, it.Day, s.requestSubject(it.SubjectKey), nil
	}
	return l.setRequest(ctx, it, now)
}

// setRequest is requestOf for an item of a set.
func (l *workLedger) setRequest(ctx context.Context, it workitem.Item, now time.Time,
) (job string, day contracts.Day, subject string, err error) {
	for _, declared := range l.sets {
		pull := declared.history && it.DatasetID == barsHistory
		if it.DatasetID != declared.dataset && it.DatasetID != declared.refresh && !pull {
			continue
		}
		set, built, err := l.host.resolve(ctx, declared, utcDay(now))
		if err != nil {
			return "", "", "", err
		}
		if !built || !containsSubject(set, it.SubjectKey) || !workitem.Decide(it, workitem.Facts{Now: now}).Run {
			continue
		}
		day := it.Day
		switch {
		case pull:
			day, err = l.read.dueDay(ctx, set.calendar, now)
		case it.DatasetID == set.dataset:
			day, err = l.read.requestDay(ctx, set, it.Day)
		}
		if err != nil || day == "" {
			return "", "", "", err
		}
		return set.job, day, it.SubjectKey, nil
	}
	return "", "", "", nil
}

// ByLedger reports whether the ticker is to run by the ledger, and from then on no pass runs beside its due query.
// Without a ledger or a poster it keeps its own checks.
func (c *consoleReconciler) ByLedger() bool {
	if c.host == nil || c.host.post == nil {
		return false
	}
	l := c.host.workOf()
	if l == nil {
		return false
	}
	l.runByDue()
	return true
}

// NextDue is the host's.
func (c *consoleReconciler) NextDue() time.Time { return c.host.NextDue() }

// RunDue is the host's.
func (c *consoleReconciler) RunDue(ctx context.Context) error { return c.host.RunDue(ctx) }

// Audit is the host's.
func (c *consoleReconciler) Audit(ctx context.Context) error { return c.host.Audit(ctx) }
