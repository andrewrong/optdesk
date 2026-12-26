package main

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/store/workitem"
)

// Design: docs/contracts/store/workitem.md: what the runner is told about a key of a ledger job (runner.Ledgered).

var (
	_ runner.Ledgered = gatedJob{}
	_ runner.Ledgered = computedJob{}
)

// wakeStep rounds the times the runner is told up, so that items due close together are checked in one go.
const wakeStep = 5 * time.Minute

// LedgerCheck shares the reads of the stored days within one check.
func (g gatedJob) LedgerCheck(ctx context.Context) context.Context { return withSharedViews(ctx) }

// LedgerVerdict says whether a run of the key may start, without starting one.
func (g gatedJob) LedgerVerdict(ctx context.Context, day contracts.Day, key contracts.ExpectedKey,
) (runner.LedgerVerdict, error) {
	l := g.ledger
	l.mu.Lock()
	defer l.mu.Unlock()
	set, ok := l.setOf(g.ID())
	if !ok {
		return runner.LedgerVerdict{}, fmt.Errorf("no set of %s", g.ID())
	}
	now := l.host.clk.Now().UTC()
	to := day
	if set.contracts == nil {
		closed, err := l.closedDay(ctx, set.calendar, now)
		if err != nil {
			return runner.LedgerVerdict{}, err
		}
		to = min(day, closed)
	}
	open, err := l.openBySubject(ctx, set, []string{key.SubjectKey})
	if err != nil {
		return runner.LedgerVerdict{}, err
	}
	items := open[key.SubjectKey]
	quiet, err := l.quiet(ctx, set, key.SubjectKey, to, items)
	if err != nil {
		return runner.LedgerVerdict{}, err
	}
	waits := false
	if !quiet {
		a, _, err := l.judgeRun(ctx, g, day, key)
		if err != nil {
			return runner.LedgerVerdict{}, err
		}
		if a.blocked == nil {
			return runner.LedgerVerdict{State: runner.LedgerRun}, nil
		}
		if e, ok := a.blocked.Err.(ledgerError); ok {
			waits = e.waits
		}
		if open, err = l.openBySubject(ctx, set, []string{key.SubjectKey}); err != nil {
			return runner.LedgerVerdict{}, err
		}
		items = open[key.SubjectKey]
	}
	if set.refresh != "" {
		refresh, run, err := l.refreshVerdict(ctx, set, key.SubjectKey, day, now)
		if err != nil || run {
			return runner.LedgerVerdict{State: runner.LedgerRun}, err
		}
		items = append(items, refresh...)
	}
	var next time.Time
	for _, it := range items {
		if it.Day <= day && it.NextTryAt.After(now) {
			next = earliest(next, it.NextTryAt)
		}
	}
	switch {
	case !next.IsZero():
		return laterAt(next), nil
	case waits:
		return runner.LedgerVerdict{State: runner.LedgerWaiting}, nil
	}
	return runner.LedgerVerdict{State: runner.LedgerSettled}, nil
}

// refreshVerdict says whether the planned refresh of the day may run; when not, it returns the refresh item if that
// is still open. The caller holds mu.
func (l *workLedger) refreshVerdict(ctx context.Context, set workSet, subject string, day contracts.Day, now time.Time,
) (open []workitem.Item, run bool, err error) {
	contracted := set.contracts == nil || containsSubject(set, subject)
	due, err := l.refreshOf(ctx, set.refresh, subject, day, contracted, now)
	if err != nil || due != nil {
		return nil, due != nil, err
	}
	it, found, err := l.items.Get(ctx, workitem.Key{DatasetID: set.refresh, SubjectKey: subject, Day: day})
	if err != nil {
		return nil, false, fmt.Errorf("read the work item: %w", err)
	}
	if found && (it.State == workitem.StatePending || it.State == workitem.StateRetry) {
		open = append(open, it)
	}
	return open, false, nil
}

// LedgerVerdict of a computed figure is that of its item. A figure whose gates are not there is parked.
func (c computedJob) LedgerVerdict(ctx context.Context, day contracts.Day, key contracts.ExpectedKey,
) (runner.LedgerVerdict, error) {
	l := c.ledger
	since := l.mark()
	it, found, err := l.items.Get(ctx, workitem.Key{DatasetID: key.DatasetID, SubjectKey: key.SubjectKey, Day: day})
	if err != nil {
		return runner.LedgerVerdict{}, fmt.Errorf("read the work item: %w", err)
	}
	now := l.host.clk.Now().UTC()
	switch {
	case !found:
	case it.State == workitem.StateDone || it.State == workitem.StateConfirmedNone || it.State == workitem.StateGivenUp:
		return runner.LedgerVerdict{State: runner.LedgerSettled}, nil
	case it.State == workitem.StateRunning && it.Deadline.After(now):
		return laterAt(it.Deadline), nil
	case it.NextTryAt.Equal(waitingAt):
		return runner.LedgerVerdict{State: runner.LedgerWaiting}, nil
	case it.NextTryAt.After(now):
		return laterAt(it.NextTryAt), nil
	}
	ready, err := l.gatesReady(ctx, c.Job, day, key, nil)
	if err != nil {
		return runner.LedgerVerdict{}, err
	}
	if ready {
		return runner.LedgerVerdict{State: runner.LedgerRun}, nil
	}
	return runner.LedgerVerdict{State: runner.LedgerWaiting}, l.park(ctx, c.Job, day, key, since)
}

func laterAt(at time.Time) runner.LedgerVerdict {
	return runner.LedgerVerdict{State: runner.LedgerLater, At: at.Add(wakeStep - 1).Truncate(wakeStep)}
}
