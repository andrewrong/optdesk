package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/pages/data_health_page"
	"github.com/andrewrong/optdesk/internal/store"
)

// Design: docs/design/auto-catch-up.md#4. A coverage cell is per dataset, so a gap day says nothing about which job can
// fill it. The pass asks the job: a day is queued for a job only when a key the job still plans is open.

// keyOwner tells, for one job, whether a day has a key the job plans that is still open.
type keyOwner struct {
	job    contracts.Job
	ledger store.OpsLedger
}

// ownerOf returns the owner check of the job with the id, or nil when the host has no ledger or no such job.
func (h *consoleHost) ownerOf(id string) *keyOwner {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ledger == nil {
		return nil
	}
	i := slices.IndexFunc(h.jobs, func(j contracts.Job) bool { return j.ID() == id })
	if i < 0 {
		return nil
	}
	return &keyOwner{job: h.jobs[i], ledger: h.ledger}
}

// hasOpenKey reports whether a key the job plans for day is open in the ledger. The state of a key follows
// rd.coverage_day_r1: missing, expired and partial are open; present, a no_value that ended normally and unfillable
// are not. Keys the day's plan did not record are not counted, as the view counts only expected keys.
func (o *keyOwner) hasOpenKey(ctx context.Context, day contracts.Day) (bool, error) {
	open, err := o.openKeys(ctx, day, false)
	return len(open) > 0, err
}

// openKeys is the keys the job plans for day that are open in the ledger. A key the stored plan of the day lacks is
// counted when unrecorded is set: a run of the day adds it and it has no data.
func (o *keyOwner) openKeys(ctx context.Context, day contracts.Day, unrecorded bool) ([]contracts.ExpectedKey, error) {
	planned, _, err := o.job.Plan(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("plan %s: %w", day, err)
	}
	expected, _, err := o.ledger.Expected(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("expected %s: %w", day, err)
	}
	present, err := o.ledger.Present(ctx, day)
	if err != nil {
		return nil, fmt.Errorf("present %s: %w", day, err)
	}
	var runs []store.Run
	var open []contracts.ExpectedKey
	for _, k := range planned {
		if !unrecorded && !slices.Contains(expected, k) {
			continue
		}
		st, ok := present[k]
		if !ok {
			open = append(open, k)
			continue
		}
		if st == store.StatusPresent {
			continue
		}
		if runs == nil {
			if runs, err = o.ledger.Runs(ctx, day); err != nil {
				return nil, fmt.Errorf("runs %s: %w", day, err)
			}
		}
		if noValueOpen(newestRunOf(runs, k)) {
			open = append(open, k)
		}
	}
	return open, nil
}

// daySubjects names what a day of a job lacks; known is false when that cannot be told.
type daySubjects func(ctx context.Context, day contracts.Day) (subjects []string, known bool)

// openSubjectsOf is the daySubjects of the job with the id: the sorted subjects of its open keys. It cannot tell
// when the host has no such job or no ledger, or a read fails; the request then names nothing, and unforced it
// leaves the keys confirmed without value alone.
func (h *consoleHost) openSubjectsOf(id string) daySubjects {
	o := h.ownerOf(id)
	return func(ctx context.Context, day contracts.Day) ([]string, bool) {
		if o == nil {
			return nil, false
		}
		keys, err := o.openKeys(ctx, day, true)
		if err != nil {
			if h.log != nil {
				h.log.Warn("open keys not read", "component", "ot", "job", id, "day", string(day), "error", err.Error())
			}
			return nil, false
		}
		var out []string
		for _, k := range keys {
			out = append(out, k.SubjectKey)
		}
		slices.Sort(out)
		return slices.Compact(out), true
	}
}

// newestRunOf is the newest run of the key: a run with no finish time first, then the latest finish, then the greater id.
func newestRunOf(runs []store.Run, k contracts.ExpectedKey) *store.Run {
	var best *store.Run
	for i := range runs {
		r := &runs[i]
		if r.Key != k {
			continue
		}
		if best == nil || newerRun(r, best) {
			best = r
		}
	}
	return best
}

func newerRun(a, b *store.Run) bool {
	switch {
	case a.FinishedAt.IsZero() != b.FinishedAt.IsZero():
		return a.FinishedAt.IsZero()
	case !a.FinishedAt.Equal(b.FinishedAt):
		return a.FinishedAt.After(b.FinishedAt)
	}
	return a.ID > b.ID
}

// noValueOpen says whether a no_value key whose newest run is r counts as open (expired or partial).
func noValueOpen(r *store.Run) bool {
	if r == nil {
		return false
	}
	switch {
	case r.ReasonCode == "window_passed" || r.ReasonCode == "outage" || strings.HasPrefix(r.ReasonCode, "input_unfillable:"):
		return false
	case r.ReasonCode == "partial":
		return true
	}
	return r.Status != store.RunDone || r.ErrorCode != "" || r.ReasonCode == "expired" || r.ReasonCode == "crashed_repeatedly"
}

// dropNotOwned removes the gap cells of a day with no open key of the job. A day whose ledger or plan cannot be read
// stays, with a warning, so a failed read never loses a repair.
func (h *consoleHost) dropNotOwned(ctx context.Context, cells []data_health_page.Cell, o *keyOwner) []data_health_page.Cell {
	gaps := gapSet(cells)
	out := cells[:0:0]
	for _, c := range cells {
		if gaps[c.Day] {
			open, err := o.hasOpenKey(ctx, c.Day)
			if err != nil && h.log != nil {
				h.log.Warn("catch-up key ownership read failed", "component", "ot", "job", o.job.ID(), "day", string(c.Day),
					"error", err.Error())
			}
			if err == nil && !open {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}
