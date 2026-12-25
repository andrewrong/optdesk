package sched

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// reasonSlot is the reason of a slot check in its log line.
const reasonSlot = "slot"

// slotChecker is the optional method of the runner.Reconciler: CheckSlot checks day for the jobs jobIDs alone,
// starting their due keys through spawn without waiting for them. It does not change what NextWake answers.
type slotChecker interface {
	CheckSlot(ctx context.Context, day contracts.Day, jobIDs []string, spawn runner.Spawn) error
}

// slotOnly are the jobs of the starts in (mark, now] when a slot check is all that is due: every one of them
// repeats (a positive Every), and neither the check after the start (firstCheck) nor the wake-up of the last
// check is. It is nil when a full check is due, nothing is, or the reconciler has no slot check.
func (t *ticker) slotOnly(mark, now, firstCheck time.Time) []string {
	p := t.starts.Load()
	if _, ok := t.rec.(slotChecker); !ok || p == nil {
		return nil
	}
	if up := t.wakeAt.Load(); (up != nil && !up.at.After(now)) || (!firstCheck.IsZero() && !now.Before(firstCheck)) {
		return nil
	}
	var ids []string
	for _, s := range *p {
		if !s.At.After(mark) || s.At.After(now) || slices.Contains(ids, s.JobID) {
			continue
		}
		if !t.repeats(s.JobID) {
			return nil
		}
		ids = append(ids, s.JobID)
	}
	return ids
}

func (t *ticker) repeats(jobID string) bool {
	return slices.ContainsFunc(t.jobs, func(j contracts.Job) bool { return j.ID() == jobID && runner.RulesOf(j).Every > 0 })
}

// lastStart reports whether one of jobIDs has no start in (now, until].
func (t *ticker) lastStart(jobIDs []string, now, until time.Time) bool {
	p := t.starts.Load()
	return p != nil && slices.ContainsFunc(jobIDs, func(id string) bool {
		return !slices.ContainsFunc(*p, func(s Start) bool { return s.JobID == id && s.At.After(now) && !s.At.After(until) })
	})
}

// withRetry is the wake-up up, nil when there is none, made to check the jobs jobIDs no later than retry; changed
// is false when up already does, as a full check does.
func withRetry(up *wakeUp, retry time.Time, jobIDs []string) (next wakeUp, changed bool) {
	earlier := up != nil && !retry.Before(up.at)
	if earlier && !up.req.Targeted {
		return wakeUp{}, false
	}
	next = wakeUp{at: retry, reason: reasonRetry, req: shared.Request{Targeted: true}}
	if up != nil {
		next.req.Today, next.req.Jobs = up.req.Today, slices.Clone(up.req.Jobs)
	}
	if earlier {
		next.at, next.reason = up.at, up.reason
	}
	for _, id := range jobIDs {
		if !slices.Contains(next.req.Jobs, id) {
			next.req.Jobs = append(next.req.Jobs, id)
		}
	}
	return next, true
}

// checkSlot is the worker task of a slot check. It syncs no gaps and keeps the wake-up of the last full check,
// which syncs them. A key left missing (an error, a held lock, a retryable run) is run again by the next start of
// its job; with no start within retryEvery, the job is checked then, or with the wake-up that is due earlier.
func (t *ticker) checkSlot(ctx context.Context, day contracts.Day, jobIDs []string) {
	c, ok := t.rec.(slotChecker)
	if !ok {
		return
	}
	started := t.clk.Now()
	cctx, cancel := context.WithTimeout(ctx, reconcileTimeout)
	defer cancel()
	if err := c.CheckSlot(cctx, day, jobIDs, t.group.spawn); err != nil {
		t.log.Error("slot check failed", slog.String("day", string(day)), slog.String("kind", errorKind(err)))
	}
	now := t.clk.Now()
	up := t.wakeAt.Load()
	if t.lastStart(jobIDs, now, now.Add(retryEvery)) {
		if next, changed := withRetry(up, now.Add(retryEvery), jobIDs); changed {
			up = &next
			t.wakeAt.Store(up)
			select {
			case t.wake <- struct{}{}:
			default:
			}
		}
	}
	next, ok := t.nextSlot(now)
	if up != nil && (!ok || up.at.Before(next)) {
		next = up.at
	}
	t.log.Info("check done", slog.String("reason", reasonSlot), slog.String("woken_by", reasonSlot),
		slog.String("jobs", strings.Join(jobIDs, ",")), slog.Time("next", next.UTC()), slog.Duration("duration", now.Sub(started)),
		slog.Int("planned_days", 1), slog.Int("planned_jobs", len(jobIDs)), slog.Int("days_checked", 1), slog.Int("days_skipped", 0))
}

// errorKind is what a log line says of err: the kind of a TypedError, never its text.
func errorKind(err error) string {
	if te, ok := errors.AsType[contracts.TypedError](err); ok {
		return string(te.Kind())
	}
	return "error"
}
