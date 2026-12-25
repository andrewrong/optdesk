package main

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/fillprogress"
	"github.com/andrewrong/optdesk/internal/store/jobrequest"
)

// The pass of the work ledger: it asks, by name, for the subjects that have an item that may run. It runs at the start
// of the process, at the earliest next time of the ledger, after each close and at the latest every workEvery.

// workEvery is the longest time between two passes.
const workEvery = time.Hour

// passScope is the scope of a request of the pass: its force is not the owner's. It is stored with the request, so a
// request that waits over a restart still says whose it is. The two jobs do not read a scope.
const passScope = "work"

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

// wakeAt brings the next pass forward to at.
func (l *workLedger) wakeAt(at time.Time) {
	l.state.Lock()
	defer l.state.Unlock()
	if at.Before(l.nextAt) {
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
		h.fillWarn("work ledger pass stopped", err)
		next = h.clk.Now().Add(catchUpEvery)
	}
	if !next.IsZero() {
		l.wakeAt(next)
	}
}

// pass asks for the open items that may run. It returns the earliest time after now at which there may be more, zero
// when none is before the ordinary next pass.
func (l *workLedger) pass(ctx context.Context) (time.Time, error) {
	now := l.host.clk.Now().UTC()
	var wake time.Time
	var wants []fillWant
	for _, declared := range l.sets {
		set, built, err := l.host.resolve(ctx, l.read, declared, utcDay(now))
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
		views, err := l.sync(ctx, set, set.subjects, due)
		l.mu.Unlock()
		if err != nil {
			return wake, err
		}
		byDay := map[contracts.Day][]string{}
		rerun := map[contracts.Day]bool{}
		for _, subject := range set.subjects {
			view := views[subject]
			for _, v := range view.open {
				if v.Item.NextTryAt.After(now) {
					wake = earliest(wake, v.Item.NextTryAt)
				}
			}
			for _, end := range runEnds(view, fillSpan[set.dataset]) {
				day, err := l.read.requestDay(ctx, set, end)
				if err != nil {
					return wake, err
				}
				byDay[day] = append(byDay[day], subject)
				// The next session after a holiday may have its value: the backfiller skips it unless forced.
				rerun[day] = rerun[day] || (day != end && view.hasValue(day))
			}
		}
		for day, subjects := range byDay {
			slices.Sort(subjects)
			asked := map[string][]fillprogress.Range{}
			for _, s := range slices.Compact(subjects) {
				asked[s] = nil
			}
			wants = append(wants, fillWant{set: set, job: set.job, day: day, asked: asked, rerun: rerun[day]})
		}
	}
	left, err := l.send(ctx, wants)
	if left {
		wake = earliest(wake, now.Add(catchUpEvery))
	}
	return wake, err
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

// send makes the fillCap newest requests, oldest first. left says that some remain.
func (l *workLedger) send(ctx context.Context, wants []fillWant) (left bool, err error) {
	h := l.host
	slices.SortFunc(wants, func(a, b fillWant) int { return cmp.Or(cmp.Compare(b.day, a.day), cmp.Compare(a.job, b.job)) })
	if len(wants) > fillCap {
		wants, left = wants[:fillCap], true
	}
	slices.Reverse(wants)
	for _, w := range wants {
		force, err := h.force(ctx, w)
		if err != nil {
			return left, err
		}
		res, err := h.post.Enqueue(ctx, jobrequest.Request{JobID: w.job, Day: string(w.day), Force: force || w.rerun, Scope: passScope,
			Subjects: slices.Sorted(maps.Keys(w.asked))})
		if err != nil {
			return left, fmt.Errorf("request %s of %s: %w", w.job, w.day, err)
		}
		if res.Outcome != jobrequest.EnqueueCreated && res.Outcome != jobrequest.EnqueueExisting {
			left = true
		}
	}
	if h.log != nil && len(wants) > 0 {
		h.log.Info("work ledger pass", "component", "ot", "requested", len(wants), "left", left)
	}
	return left, nil
}
