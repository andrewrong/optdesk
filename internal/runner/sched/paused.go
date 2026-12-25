package sched

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// Design: docs/design/scheduler.md Decision 8 (jobs paused because a dependency is unreachable).

// WithPausedReason tells a gap syncer or a ticker built by this package which left-out reason means the job is only
// paused until a dependency is back. A job left out for it gets no preflight_failed gap and is probed again within a
// minute. An empty reason, or any other value, leaves it unchanged.
func WithPausedReason(v any, reason string) {
	switch x := v.(type) {
	case *gapSyncer:
		x.paused = reason
	case *ticker:
		x.pausedReason = reason
	}
}

// pausedProbeEvery is how often the paused jobs are probed: a job is back within a minute of its dependency.
const pausedProbeEvery = 30 * time.Second

// isPaused reports whether a job left out for why is paused under the paused reason.
func isPaused(paused, why string) bool { return paused != "" && why == paused }

// JobGapClearer is the optional side of a runner.GapSyncer that is called after the Syncs of every check, also when
// they walked no day: it clears the preflight_failed gaps, of every day, of the jobs that are not in disabled.
type JobGapClearer interface {
	ClearJobGaps(ctx context.Context, disabled map[string]string) error
}

// ClearJobGaps implements JobGapClearer.
func (g *gapSyncer) ClearJobGaps(ctx context.Context, disabled map[string]string) error {
	status, err := g.sched.Status(ctx)
	if err != nil {
		return err
	}
	return g.clearJobGaps(ctx, disabled, status.Gaps)
}

// clearBack calls the JobGapClearer of the gap syncer, if it has one, under syncTimeout.
func (t *ticker) clearBack(ctx context.Context) {
	c, ok := t.gaps.(JobGapClearer)
	if !ok {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	if err := c.ClearJobGaps(cctx, t.disabledCopy()); err != nil {
		t.log.Error("clear job gaps failed", slog.String("kind", errorKind(err)))
	}
}

// reprobe runs probe and makes tn a reconcile turn when a job is back.
func (t *ticker) reprobe(ctx context.Context, tn *turn, probe func(context.Context)) {
	was := t.disabledCopy()
	probe(ctx)
	if len(t.disabled) < len(was) { // a job is back: look at what it is missing
		tn.reconcile, tn.reason, tn.req = true, reasonRetry, shared.Request{}
		t.wakeAt.Store(nil)
	} else if !maps.Equal(was, t.disabled) {
		t.refreshedAt = time.Time{} // write the new reason
	}
}

// probePaused re-probes the paused jobs alone.
func (t *ticker) probePaused(ctx context.Context) {
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(t.disabled)) {
		if isPaused(t.pausedReason, t.disabled[id]) {
			ids = append(ids, id)
		}
	}
	t.probeJobs(ctx, ids)
}

// anyPaused reports whether a left-out job is paused; the worker goroutine calls it.
func (t *ticker) anyPaused() bool {
	for _, why := range t.disabled {
		if isPaused(t.pausedReason, why) {
			return true
		}
	}
	return false
}

// nextPausedProbe is the next look at the paused jobs: pausedProbeEvery after a turn that probed them, else unchanged.
func nextPausedProbe(now, next time.Time, probed bool) time.Time {
	if probed {
		return now.Add(pausedProbeEvery)
	}
	return next
}

// pausedDue reports whether the paused jobs are to be probed now.
func (t *ticker) pausedDue(now, next time.Time) bool { return t.paused.Load() && !now.Before(next) }

// pausedWait is wait, cut short to the next look at the paused jobs; a skipped turn keeps its retry wait.
func (t *ticker) pausedWait(now, next time.Time, wait time.Duration, skipped bool) time.Duration {
	if skipped || !t.paused.Load() {
		return wait
	}
	return max(min(wait, next.Sub(now)), 0)
}

// probe re-probes every left-out job when the reconciler can; a passing job leaves the map.
func (t *ticker) probe(ctx context.Context) {
	t.probeJobs(ctx, slices.Sorted(maps.Keys(t.disabled)))
}

// probeJobs re-probes the left-out jobs ids.
func (t *ticker) probeJobs(ctx context.Context, ids []string) {
	p, ok := t.rec.(runner.Prober)
	if !ok {
		return
	}
	for _, id := range ids {
		pctx, cancel := context.WithTimeout(ctx, probeTimeout)
		reason := p.Probe(pctx, id)
		cancel()
		if reason == "" {
			delete(t.disabled, id)
		} else {
			t.disabled[id] = reason
		}
	}
}
