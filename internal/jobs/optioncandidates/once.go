package optioncandidates

import (
	"context"
	"log/slog"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// onceGuard lets one run per session day through for the slot of a job (each job value has one slot). A second
// trigger of the same day, while the first runs or after it succeeded, is skipped; a failed run frees the day so a
// retry can write. It guards one process; the database claim of the slot (candidatecur.Row.Slot) guards across processes.
type onceGuard struct {
	mu   sync.Mutex
	days map[contracts.Day]bool
}

func newOnceGuard() *onceGuard { return &onceGuard{days: map[contracts.Day]bool{}} }

func (g *onceGuard) claim(day contracts.Day) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.days[day] {
		return false
	}
	g.days[day] = true
	return true
}

func (g *onceGuard) release(day contracts.Day) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.days, day)
}

// once runs run for the day unless the slot already ran; a nil guard (a recompute copy) always runs. A skipped
// trigger logs at INFO and returns an empty, successful result.
func (j *job) once(ctx context.Context, day contracts.Day, run func() contracts.JobResult) contracts.JobResult {
	if j.guard == nil {
		return run()
	}
	if !j.guard.claim(day) {
		j.logSkipped(ctx, day)
		return contracts.JobResult{}
	}
	res := run()
	if res.Err != nil {
		j.guard.release(day)
	}
	return res
}

func (j *job) logSkipped(ctx context.Context, day contracts.Day) {
	j.logger().LogAttrs(ctx, slog.LevelInfo, "candidate run skipped, the slot already ran",
		slog.String("component", "jobs"), slog.String("job", j.m.ID), slog.String("session_day", string(day)))
}
