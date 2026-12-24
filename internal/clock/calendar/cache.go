package calendar

import (
	"context"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
)

const (
	// margin is how many days on each side of the asked range one read of the source takes.
	margin = 400
	// maxAge is how long rows are answered from memory: a write of the table is seen at most this late.
	maxAge = 10 * time.Minute
)

// cache is a clock.SessionSource that keeps the rows of src in memory by calendar. It is safe for
// concurrent use; one read per calendar is in flight at a time.
type cache struct {
	src clock.SessionSource
	clk clock.Clock

	mu      sync.Mutex // guards entries, the map only
	entries map[string]*entry
}

// entry is the rows of one calendar between from and to. lock guards the fields after it; it is a
// channel so that a caller whose context ends does not wait for a slow read.
type entry struct {
	lock     chan struct{}
	loaded   bool
	loadedAt time.Time
	from, to contracts.Day
	rows     []contracts.SessionDay
}

func newCache(src clock.SessionSource, clk clock.Clock) *cache {
	return &cache{src: src, clk: clk, entries: map[string]*entry{}}
}

func (c *cache) entry(calendarID string) *entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[calendarID]
	if e == nil {
		e = &entry{lock: make(chan struct{}, 1)}
		c.entries[calendarID] = e
	}
	return e
}

// SessionDays answers from memory, reading src first when the range is not held. A failed read
// leaves the entry as it was.
func (c *cache) SessionDays(ctx context.Context, calendarID string, from, to contracts.Day) ([]contracts.SessionDay, error) {
	first, err1 := time.Parse(dayLayout, string(from))
	last, err2 := time.Parse(dayLayout, string(to))
	if err1 != nil || err2 != nil {
		return c.src.SessionDays(ctx, calendarID, from, to) // not a day: the source says what it is
	}
	e := c.entry(calendarID)
	select {
	case e.lock <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-e.lock }()
	now := c.clk.Now()
	fresh := e.loaded && now.Sub(e.loadedAt) <= maxAge
	if !fresh || from < e.from || to > e.to {
		lo := contracts.Day(first.AddDate(0, 0, -margin).Format(dayLayout))
		hi := contracts.Day(last.AddDate(0, 0, margin).Format(dayLayout))
		if fresh { // widen, so that two far days in turn do not read every time
			lo, hi = min(lo, e.from), max(hi, e.to)
		}
		rows, err := c.src.SessionDays(ctx, calendarID, lo, hi)
		if err != nil {
			return nil, err
		}
		e.loaded, e.loadedAt, e.from, e.to, e.rows = true, now, lo, hi, rows
	}
	var out []contracts.SessionDay
	for _, r := range e.rows {
		if d := contracts.Day(r.SessionDay.Format(dayLayout)); d >= from && d <= to {
			out = append(out, r)
		}
	}
	return out, nil
}
