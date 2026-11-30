// Package shared holds code common to several data sources.
package shared

import (
	"sync"
	"time"
)

// Pacer hands out request slots at least one interval apart (the interval is passed to Reserve). It never sleeps and never reads a
// clock: the caller passes the current instant and waits for the returned duration.
type Pacer struct {
	mu   sync.Mutex
	next time.Time
}

// Reserve takes the next slot, given the current instant and the interval, and returns how long the caller must
// wait before using it.
func (p *Pacer) Reserve(now time.Time, interval time.Duration) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	slot := now
	if p.next.After(now) {
		slot = p.next
	}
	p.next = slot.Add(interval)
	return slot.Sub(now)
}
