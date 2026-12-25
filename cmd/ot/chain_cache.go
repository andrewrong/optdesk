package main

import (
	"context"
	"log/slog"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/compute/optionevidenceapi"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/optionday"
)

// cachedDays is the number of session days kept for each underlying.
const cachedDays = 2

// noChain is the mark of a chain that has no row.
const noChain = "none"

// chainMarker is a day reader that says, in one query, when the chains were last written: by underlying and day, a
// text that changes with every write, for the two newest days of each underlying.
type chainMarker interface {
	ChainMarks(ctx context.Context) (map[int64]map[contracts.Day]string, error)
}

// markOf is the mark of the chain of an underlying on a day in marks; empty when marks cannot say (a day older than
// the ones it holds).
func markOf(marks map[int64]map[contracts.Day]string, key chainKey) string {
	days := marks[int64(key.underlying)]
	if mark, ok := days[key.day]; ok {
		return mark
	}
	older := 0
	for day := range days {
		if day < key.day {
			older++
		}
	}
	if len(days) < cachedDays || older > 0 {
		return noChain
	}
	return ""
}

// chainCache keeps the joined chains for the life of the process, so a page request rereads only a chain that was
// written since. A nil cache keeps nothing.
type chainCache struct {
	log    *slog.Logger
	mu     sync.Mutex
	chains map[int]map[contracts.Day]*chainEntry
}

// chainEntry is one chain read, done or under way; chain, mark and err are set before done is closed.
type chainEntry struct {
	done  chan struct{}
	mark  string
	chain []optionevidenceapi.ChainQuote
	err   error
}

func newChainCache(log *slog.Logger) *chainCache {
	return &chainCache{log: log, chains: map[int]map[contracts.Day]*chainEntry{}}
}

// marks reads the version marks of days; nil (every chain is then read) without a cache, without marks in the reader
// or when the read fails.
func (c *chainCache) marks(ctx context.Context, days optionday.DayReader) map[int64]map[contracts.Day]string {
	m, ok := days.(chainMarker)
	if c == nil || !ok {
		return nil
	}
	marks, err := m.ChainMarks(ctx)
	if err != nil {
		c.log.Warn("chain marks not read, the chains are read again", "component", "ot", "status", "failed", "err", causeText(err))
		return nil
	}
	return marks
}

// get returns the chain kept under key with mark, else what load reads. Callers of the same key and mark wait for one
// load. A failed load is not kept.
func (c *chainCache) get(ctx context.Context, key chainKey, mark string,
	load func() ([]optionevidenceapi.ChainQuote, error)) ([]optionevidenceapi.ChainQuote, error) {
	for {
		e, mine := c.entry(key, mark)
		if mine {
			e.chain, e.err = load()
			if e.err != nil {
				c.drop(key, e)
			}
			close(e.done)
			return e.chain, e.err
		}
		select {
		case <-e.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		if e.err == nil {
			return e.chain, nil
		}
	}
}

// entry is the entry of key with mark; mine is true when it is new and the caller has to load it.
func (c *chainCache) entry(key chainKey, mark string) (e *chainEntry, mine bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	days := c.chains[key.underlying]
	if e, ok := days[key.day]; ok && e.mark == mark {
		return e, false
	}
	if days == nil {
		days = map[contracts.Day]*chainEntry{}
		c.chains[key.underlying] = days
	}
	e = &chainEntry{done: make(chan struct{}), mark: mark}
	days[key.day] = e
	for len(days) > cachedDays {
		oldest := key.day
		for day := range days {
			oldest = slices.Min([]contracts.Day{oldest, day})
		}
		delete(days, oldest)
	}
	return e, true
}

// drop removes e, unless a newer entry took its place.
func (c *chainCache) drop(key chainKey, e *chainEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.chains[key.underlying][key.day] == e {
		delete(c.chains[key.underlying], key.day)
	}
}
