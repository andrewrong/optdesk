package main

import (
	"context"
	"slices"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store/coverage"
)

// passCoverage is a coverage.Reader that lives for one pass: it remembers what Sessions and Cells answered, so that
// the tasks of the pass that use the same window read it once. A failed read is not remembered. Each caller gets its
// own copy of the slice. It is dropped at the end of the pass, so the next pass reads again.
type passCoverage struct {
	coverage.Reader
	mu       sync.Mutex
	sessions map[sessionsKey][]coverage.Session
	cells    map[daysKey][]coverage.Cell
}

type daysKey struct{ from, to contracts.Day }

type sessionsKey struct {
	calendar string
	daysKey
}

func newPassCoverage(r coverage.Reader) *passCoverage {
	return &passCoverage{Reader: r, sessions: map[sessionsKey][]coverage.Session{}, cells: map[daysKey][]coverage.Cell{}}
}

func (p *passCoverage) Sessions(ctx context.Context, calendar string, from, to contracts.Day) ([]coverage.Session, error) {
	k := sessionsKey{calendar, daysKey{from, to}}
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.sessions[k]; ok {
		return slices.Clone(s), nil
	}
	s, err := p.Reader.Sessions(ctx, calendar, from, to)
	if err != nil {
		return nil, err
	}
	p.sessions[k] = slices.Clone(s)
	return s, nil
}

func (p *passCoverage) Cells(ctx context.Context, from, to contracts.Day) ([]coverage.Cell, error) {
	k := daysKey{from, to}
	p.mu.Lock()
	defer p.mu.Unlock()
	if c, ok := p.cells[k]; ok {
		return slices.Clone(c), nil
	}
	c, err := p.Reader.Cells(ctx, from, to)
	if err != nil {
		return nil, err
	}
	p.cells[k] = slices.Clone(c)
	return c, nil
}
