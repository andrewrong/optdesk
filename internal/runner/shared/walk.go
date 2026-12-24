package shared

import (
	"context"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Walk is what one Reconcile reports of the days it went over: how many it checked and which it left out as
// settled. It travels in the context of the call, so that a reconciler which wraps another passes it on.
type Walk struct {
	mu      sync.Mutex
	checked int
	skipped map[contracts.Day]bool
}

type walkKey struct{}

// WithWalk returns a context under which a Reconcile reports into the returned Walk.
func WithWalk(ctx context.Context) (context.Context, *Walk) {
	w := &Walk{}
	return context.WithValue(ctx, walkKey{}, w), w
}

// WalkOf is the Walk of ctx, nil when the caller asked for none; the methods of a nil Walk do nothing.
func WalkOf(ctx context.Context) *Walk {
	w, _ := ctx.Value(walkKey{}).(*Walk)
	return w
}

// Check records a day that is checked.
func (w *Walk) Check() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.checked++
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
	return w.checked, len(w.skipped)
}
