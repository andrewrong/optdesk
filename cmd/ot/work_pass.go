package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/reconcile"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// The pass of the work ledger: it asks, by name, for the subjects that have an item that may run. It runs at the start
// of the process, at the earliest next time of the ledger, after each close and at the latest every workEvery.

// workEvery is the longest time between two passes.
const workEvery = time.Hour

// passScope is the scope of a request of the pass: its force is not the owner's. It is stored with the request, so a
// request that waits over a restart still says whose it is. The jobs do not read a scope.
const passScope = "work"

// workWant is one request a pass wants to make: one job and day, for the subjects that have an item there.
type workWant struct {
	dataset  string
	job      string
	day      contracts.Day
	subjects []string
	// items are the computed items the request is for.
	items []workitem.Item
}

// setWork turns the work ledger on.
func (h *consoleHost) setWork(l *workLedger) {
	h.mu.Lock()
	h.work = l
	h.mu.Unlock()
}

func (h *consoleHost) workOf() *workLedger {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.work
}

// settleKey tells the runner that the ledger has ended the item of a key without a value (reconcile.Settle).
func (h *consoleHost) settleKey(ctx context.Context, day contracts.Day, key contracts.ExpectedKey) error {
	h.mu.Lock()
	rec := h.bf
	h.mu.Unlock()
	return reconcile.Settle(ctx, rec, day, key)
}

// wakeAt brings the next pass forward to at.
func (l *workLedger) wakeAt(at time.Time) {
	l.state.Lock()
	defer l.state.Unlock()
	// By the ledger alone, zero is "none known"; else it is the start of the process, which passes anyway.
	if at.Before(l.nextAt) || (l.dueOnly && l.nextAt.IsZero()) {
		l.nextAt = at
	}
}

func (l *workLedger) due(now time.Time) bool {
	l.state.Lock()
	defer l.state.Unlock()
	return !now.Before(l.nextAt)
}

func (l *workLedger) setNext(at time.Time) {
	l.state.Lock()
	defer l.state.Unlock()
	l.nextAt = at
}

// workTurn runs the pass of the ledger when it is due.
func (h *consoleHost) workTurn(ctx context.Context) {
	l := h.workOf()
	if l == nil || h.post == nil || !l.due(h.clk.Now()) {
		return
	}
	ctx, cancel := clockTimeout(ctx, h.clk, catchUpTimeout)
	defer cancel()
	// Set before the pass, so that a wake during it is not lost.
	l.setNext(h.clk.Now().Add(workEvery))
	next, err := l.pass(ctx)
	if err != nil {
		h.workWarn("work ledger pass stopped", err)
		next = h.clk.Now().Add(catchUpEvery)
	}
	if !next.IsZero() {
		l.wakeAt(next)
	}
}

// pass asks for the open items that may run. It returns the earliest time after now at which there may be more, zero
// when none is before the ordinary next pass.
func (l *workLedger) pass(ctx context.Context) (time.Time, error) {
	ctx = withSharedViews(ctx)
	now := l.host.clk.Now().UTC()
	var wake time.Time
	l.forgetPlans()
	// The computed items do not hold back the fetching: a failed read of them is tried again at the next pass.
	wants, err := l.computeWants(ctx)
	if err != nil {
		l.host.workWarn("computed items not asked", err)
		wants = nil
		wake = now.Add(catchUpEvery)
	}
	account, at := l.dayWants(ctx, now)
	wants, wake = append(wants, account...), earliest(wake, at)
	for _, declared := range l.sets {
		set, built, err := l.host.resolve(ctx, declared, utcDay(now))
		if err != nil {
			return wake, err
		}
		if !built || len(set.subjects) == 0 {
			continue
		}
		closed, err := l.read.nextClose(ctx, set.calendar, now)
		if err != nil {
			return wake, err
		}
		wake = earliest(wake, closed)
		due, err := l.read.dueDay(ctx, set.calendar, now)
		if err != nil {
			return wake, err
		}
		if due == "" {
			continue
		}
		l.mu.Lock()
		views, loud, rest, err := l.bringUp(ctx, set, due)
		l.mu.Unlock()
		if err != nil {
			return wake, err
		}
		wake = earliest(wake, rest)
		set.subjects = loud
		byDay, at, err := l.daysToAsk(ctx, set, views, due, now)
		if err != nil {
			return wake, err
		}
		wake = earliest(wake, at)
		for day, subjects := range byDay {
			slices.Sort(subjects)
			wants = append(wants, workWant{dataset: set.dataset, job: set.job, day: day, subjects: slices.Compact(subjects)})
		}
	}
	l.mu.Lock()
	l.passed = true
	l.mu.Unlock()
	asked, left, err := l.send(ctx, wants)
	if left {
		wake = earliest(wake, now.Add(catchUpEvery))
	}
	// A queued request is an attempt, also when others are left or a later one failed.
	at, markErr := l.markAsked(ctx, asked)
	return earliest(wake, at), errors.Join(err, markErr)
}

// bringUp syncs the subjects of the set that the stores have something to tell about, and returns them with their
// views; rest is the earliest next time of an item of the others. The caller holds mu.
func (l *workLedger) bringUp(ctx context.Context, set workSet, due contracts.Day,
) (views map[string]*subjectView, loud []string, rest time.Time, err error) {
	open, err := l.openBySubject(ctx, set, set.subjects)
	if err != nil {
		return nil, nil, rest, err
	}
	for _, subject := range set.subjects {
		// Only the first pass of a process leaves the stores unread: a later one looks for values that were lost.
		quiet := false
		if !l.passed {
			if quiet, err = l.quiet(ctx, set, subject, due, open[subject]); err != nil {
				return nil, nil, rest, err
			}
		}
		if !quiet {
			loud = append(loud, subject)
			continue
		}
		for _, it := range open[subject] {
			rest = earliest(rest, it.NextTryAt)
		}
	}
	if len(loud) == 0 {
		return nil, nil, rest, nil
	}
	views, err = l.sync(ctx, set, loud, due)
	return views, loud, rest, err
}

// daysToAsk are the subjects of the set to ask for by the day of the request. wake is the earliest next time of an
// item after now, zero when none waits.
func (l *workLedger) daysToAsk(ctx context.Context, set workSet, views map[string]*subjectView, due contracts.Day,
	now time.Time,
) (byDay map[contracts.Day][]string, wake time.Time, err error) {
	byDay = map[contracts.Day][]string{}
	for _, subject := range set.subjects {
		view := views[subject]
		wake = earliest(wake, view.nextAfter(now))
		if view.pullMayRun(due) {
			byDay[due] = append(byDay[due], subject)
		}
		for _, end := range runEnds(view, set.span) {
			day, err := l.read.requestDay(ctx, set, end)
			if err != nil {
				return nil, wake, err
			}
			byDay[day] = append(byDay[day], subject)
		}
	}
	return byDay, wake, nil
}

// nextAfter is the earliest next time after now of an open item of the subject, zero when there is none.
func (v *subjectView) nextAfter(now time.Time) time.Time {
	var out time.Time
	for _, item := range slices.Concat(slices.Collect(maps.Values(v.open)), v.pulls) {
		if at := item.Item.NextTryAt; at.After(now) {
			out = earliest(out, at)
		}
	}
	return out
}

// runEnds are the last days of the runs of consecutive days of the view whose items may run, each run at most span
// calendar days long (0: no limit). One request for such a day fetches its run.
func runEnds(view *subjectView, span int) []contracts.Day {
	var out []contracts.Day
	var first, last contracts.Day
	for _, d := range view.days {
		run := view.open[d].Run
		if first != "" && (!run || (span > 0 && d >= addDays(first, span))) {
			out = append(out, last)
			first = ""
		}
		if !run {
			continue
		}
		if first == "" {
			first = d
		}
		last = d
	}
	if first != "" {
		out = append(out, last)
	}
	return out
}

// send makes the passCap newest requests, so that new days do not wait for old holes, and queues them oldest first. asked
// are the computed items of the requests that are queued, left says that some requests remain.
func (l *workLedger) send(ctx context.Context, wants []workWant) (asked []workitem.Item, left bool, err error) {
	h := l.host
	slices.SortFunc(wants, func(a, b workWant) int { return cmp.Or(cmp.Compare(b.day, a.day), cmp.Compare(a.job, b.job)) })
	if len(wants) > passCap {
		wants, left = wants[:passCap], true
	}
	slices.Reverse(wants)
	// The jobs of a day that read what another one stores are queued after it.
	slices.SortStableFunc(wants, func(a, b workWant) int { return cmp.Or(cmp.Compare(a.day, b.day), readersLast(a, b)) })
	for _, w := range wants {
		res, err := h.post.Enqueue(ctx, jobrequest.Request{JobID: w.job, Day: string(w.day), Force: true, Scope: passScope,
			Subjects: w.subjects})
		if err != nil {
			return asked, left, fmt.Errorf("request %s of %s: %w", w.job, w.day, err)
		}
		if res.Outcome != jobrequest.EnqueueCreated && res.Outcome != jobrequest.EnqueueExisting {
			left = true
			continue
		}
		asked = append(asked, w.items...)
	}
	if h.log != nil && len(wants) > 0 {
		h.log.Info("work ledger pass", "component", "ot", "requested", len(wants), "left", left)
	}
	return asked, left, nil
}

// readersLast orders the requests of one day: the option plan reads the lists and contracts and the pull the plan,
// statement_capture reads the sections option_ledger stores, and
// position_marks the captures of the account jobs.
func readersLast(a, b workWant) int {
	rank := func(w workWant) int {
		if n, ok := optionOrder(w.job); ok {
			return n
		}
		switch baseIDOf(w.job) {
		case jobOptionLedger:
			return 0
		case jobPositionMarks:
			return 2
		}
		return 1
	}
	return cmp.Compare(rank(a), rank(b))
}
