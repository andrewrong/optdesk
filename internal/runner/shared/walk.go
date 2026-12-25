package shared

import (
	"context"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Request is what the caller of a Reconcile asks it to look at. The zero value asks for a full check.
type Request struct {
	// Targeted asks to check only what waits and is due now; a reconciler that remembers nothing to target checks
	// everything.
	Targeted bool
	// Today asks a targeted check to check the whole of the call's day too.
	Today bool
	// Jobs are jobs a targeted check looks at on the call's day too.
	Jobs []string
	// Woken says the reconciler asked to be woken (an input arrived, or runs stored data): a targeted check then
	// also plans the days whose runs stored data again.
	Woken bool
}

// Waiting is the earliest thing a later check waits for. Dataset and Key are empty when it is a whole job or day.
type Waiting struct {
	Job, Dataset, Key, Reason string
	Day                       contracts.Day
}

// Walk carries the Request of one Reconcile and what it reports: the days it checked and which it left out as
// settled. It travels in the context of the call, so that a reconciler which wraps another passes it on.
type Walk struct {
	req      Request
	mu       sync.Mutex
	targeted bool
	checked  map[contracts.Day]bool
	skipped  map[contracts.Day]bool
	jobs     map[string]bool
	waiting  *Waiting
	// planDays and planJobs are the days and jobs a Plan was asked for.
	planDays map[contracts.Day]bool
	planJobs map[string]bool
}

type walkKey struct{}

// WithWalk returns a context under which a Reconcile does a full check and reports into the returned Walk.
func WithWalk(ctx context.Context) (context.Context, *Walk) { return WithRequest(ctx, Request{}) }

// WithRequest is WithWalk for a Reconcile asked for req.
func WithRequest(ctx context.Context, req Request) (context.Context, *Walk) {
	w := &Walk{req: req}
	return context.WithValue(ctx, walkKey{}, w), w
}

// WalkOf is the Walk of ctx, nil when the caller asked for none; the methods of a nil Walk do nothing.
func WalkOf(ctx context.Context) *Walk {
	w, _ := ctx.Value(walkKey{}).(*Walk)
	return w
}

// Request is what was asked for.
func (w *Walk) Request() Request {
	if w == nil {
		return Request{}
	}
	return w.req
}

// Target records that the check was a targeted one.
func (w *Walk) Target() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.targeted = true
}

// Targeted reports whether the check was a targeted one.
func (w *Walk) Targeted() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.targeted
}

// Check records a day that is checked.
func (w *Walk) Check(day contracts.Day) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.checked == nil {
		w.checked = map[contracts.Day]bool{}
	}
	w.checked[day] = true
}

// Days are the days checked, in order.
func (w *Walk) Days() []contracts.Day {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []contracts.Day
	for d := range w.checked {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

// Plan records jobs a targeted check looked at.
func (w *Walk) Plan(jobIDs ...string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.jobs == nil {
		w.jobs = map[string]bool{}
	}
	for _, id := range jobIDs {
		w.jobs[id] = true
	}
}

// Jobs are the jobs recorded by Plan, in order.
func (w *Walk) Jobs() []string {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []string
	for id := range w.jobs {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// Wait records the earliest thing the next check waits for.
func (w *Walk) Wait(on Waiting) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.waiting = &on
}

// Waiting is what Wait recorded; ok false when nothing was.
func (w *Walk) Waiting() (on Waiting, ok bool) {
	if w == nil {
		return Waiting{}, false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.waiting == nil {
		return Waiting{}, false
	}
	return *w.waiting, true
}

// Asked records that the Plan of jobID was asked for day.
func (w *Walk) Asked(day contracts.Day, jobID string) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.planDays == nil {
		w.planDays, w.planJobs = map[contracts.Day]bool{}, map[string]bool{}
	}
	w.planDays[day], w.planJobs[jobID] = true, true
}

// Planned are the numbers of days and of jobs that a Plan was asked for.
func (w *Walk) Planned() (days, jobs int) {
	if w == nil {
		return 0, 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.planDays), len(w.planJobs)
}

// Skip records a day that is left out as settled.
func (w *Walk) Skip(day contracts.Day) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.skipped == nil {
		w.skipped = map[contracts.Day]bool{}
	}
	w.skipped[day] = true
}

// Skipped reports whether day was left out.
func (w *Walk) Skipped(day contracts.Day) bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.skipped[day]
}

// Counts are the numbers of days checked and skipped.
func (w *Walk) Counts() (checked, skipped int) {
	if w == nil {
		return 0, 0
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.checked), len(w.skipped)
}
