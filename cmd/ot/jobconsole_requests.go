package main

import (
	"context"
	"fmt"
)

// Design: docs/design/scheduler.md: a ticker run by the ledger does not poll the request queue. It reads it when the
// queue says a request was posted, and again while the last read left something.

// requestArrivals is the optional method of the queue: it blocks until a request may have been posted.
type requestArrivals interface {
	Arrived(ctx context.Context) error
}

func (h *consoleHost) setRequestWaiting(waiting bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.requestWaiting = waiting
}

// WaitRequest blocks until a request may have been posted, or ctx ends.
func (h *consoleHost) WaitRequest(ctx context.Context) error {
	q, ok := h.q.(requestArrivals)
	if !ok {
		<-ctx.Done()
		return ctx.Err()
	}
	if err := q.Arrived(ctx); err != nil {
		return fmt.Errorf("wait for a request: %w", err)
	}
	return nil
}

// RequestWaiting reports whether the queue is to be read again. A queue that cannot say when a request was posted is
// always to be read.
func (h *consoleHost) RequestWaiting() bool {
	if _, ok := h.q.(requestArrivals); !ok {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.requestWaiting
}

// WaitRequest is the host's.
func (c *consoleReconciler) WaitRequest(ctx context.Context) error { return c.host.WaitRequest(ctx) }

// RequestWaiting is the host's. A console that is off reads nothing, so it may be asked at any time.
func (c *consoleReconciler) RequestWaiting() bool {
	if c.sw != nil {
		if _, on := c.sw.current(); !on {
			return true
		}
	}
	return c.host.RequestWaiting()
}
