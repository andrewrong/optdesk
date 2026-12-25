package sched

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner/shared"
)

// reasonPending is the reason in the log line of a check of only what was pending.
const reasonPending = "pending"

// request is what the check due at now is to look at. The check after the start, and a wake-up that is the ticker's
// own (a failed full check, nothing pending), are full. A wake-up the reconciler asked for and a job start are
// targeted: a job that does not repeat asks for the whole of today, a repeated one for itself.
func (t *ticker) request(mark, now, firstCheck time.Time) shared.Request {
	if !firstCheck.IsZero() && !now.Before(firstCheck) {
		return shared.Request{}
	}
	req := shared.Request{Targeted: true}
	if up := t.wakeAt.Load(); up != nil && !up.at.After(now) {
		if !up.req.Targeted {
			return shared.Request{}
		}
		req = up.req
		req.Jobs = slices.Clone(req.Jobs)
	}
	req.Woken = t.woken()
	if p := t.starts.Load(); p != nil {
		for _, s := range *p {
			switch {
			case !s.At.After(mark) || s.At.After(now):
			case !t.repeats(s.JobID):
				req.Today = true
			case !slices.Contains(req.Jobs, s.JobID):
				req.Jobs = append(req.Jobs, s.JobID)
			}
		}
	}
	return req
}

// walkFor is the context of the check of tn: a targeted request holds only when a full check has been made on the
// UTC date of now, so that every day has one.
func (t *ticker) walkFor(ctx context.Context, tn turn) (context.Context, *shared.Walk) {
	req := tn.req
	if dayOf(t.clk.Now()) != t.fullOn {
		req = shared.Request{}
	}
	return shared.WithRequest(ctx, req)
}

// daysToSync are the days whose gaps follow the check: those a targeted check looked at, else every day after
// cursor that the check did not skip.
func (t *ticker) daysToSync(ctx context.Context, cursor, today contracts.Day) []contracts.Day {
	walk := shared.WalkOf(ctx)
	if walk.Targeted() {
		return walk.Days()
	}
	return slices.DeleteFunc(t.walked(ctx, cursor, today), walk.Skipped)
}

// checkAttrs are the fields of the log line of a check that say what it looked at and what the next one waits for.
func checkAttrs(walk *shared.Walk) []any {
	checked, skipped := walk.Counts()
	attrs := []any{slog.Int("days_checked", checked), slog.Int("days_skipped", skipped)}
	if walk.Targeted() {
		attrs = append(attrs, slog.String("jobs", strings.Join(walk.Jobs(), ",")))
	}
	if on, ok := walk.Waiting(); ok {
		attrs = append(attrs, slog.Group("waiting", slog.String("job", on.Job), slog.String("day", string(on.Day)),
			slog.String("dataset", on.Dataset), slog.String("key", on.Key), slog.String("reason", on.Reason)))
	}
	return attrs
}
