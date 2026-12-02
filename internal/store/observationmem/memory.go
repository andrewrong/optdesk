// Package observationmem is the in-memory reference implementation of observation.Store and observation.Ledger; the
// PostgreSQL store (observationpg) follows its rules, and the tests of the other layers use it as their store.
package observationmem

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/observation"
)

var (
	_ observation.Store  = (*Memory)(nil)
	_ observation.Ledger = (*Memory)(nil)
)

type rawKey struct {
	key    completeness.Key
	source completeness.Source
}

// Memory is the reference implementation of observation.Store and observation.Ledger in memory; the PostgreSQL store follows its rules.
type Memory struct {
	mu       sync.Mutex
	raw      map[rawKey]completeness.Stored
	attempts map[completeness.Key]observation.Attempt
	valid    func(completeness.Stored) bool
}

// NewMemory returns an empty store; valid decides what the derived view counts as a value (nil = the default).
func NewMemory(valid func(completeness.Stored) bool) *Memory {
	return &Memory{raw: map[rawKey]completeness.Stored{}, attempts: map[completeness.Key]observation.Attempt{}, valid: valid}
}

// WriteRaw implements observation.Store.
func (m *Memory) WriteRaw(_ context.Context, rows []completeness.Stored) error {
	for _, r := range rows {
		if err := observation.Validate(r); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range rows {
		k := rawKey{r.Key, r.Source}
		if old, ok := m.raw[k]; ok && old.FetchedAt.After(r.FetchedAt) {
			continue
		}
		m.raw[k] = r
	}
	return nil
}

func inRange(s completeness.Stored, dataset, subject string, from, to completeness.ObservationDay) bool {
	k := s.Key
	return k.Dataset == dataset && (subject == "" || k.Subject == subject) && k.Day >= from && k.Day <= to
}

// Raw implements observation.Store.
func (m *Memory) Raw(_ context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []completeness.Stored{}
	for _, r := range m.raw {
		if inRange(r, dataset, subject, from, to) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Key.Subject != b.Key.Subject {
			return a.Key.Subject < b.Key.Subject
		}
		if a.Key.Day != b.Key.Day {
			return a.Key.Day < b.Key.Day
		}
		return a.Source < b.Source
	})
	return out, nil
}

// View implements observation.Store.
func (m *Memory) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	raw, err := m.Raw(ctx, dataset, subject, from, to)
	if err != nil {
		return nil, err
	}
	return observation.Derive(raw, m.valid), nil
}

// RecordAttempt implements observation.Ledger.
func (m *Memory) RecordAttempt(_ context.Context, key completeness.Key, when, nextAfter time.Time, lastError string, ev *completeness.Evidence) error {
	if key.Dataset == "" || key.Day == "" {
		return errors.New("observation: attempt needs a dataset and a day")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.attempts[key]
	a.Key = key
	a.Attempts++
	a.NextAfter, a.LastError, a.LastAt = nextAfter, lastError, when
	if ev != nil {
		a.Evidence = ev
	}
	m.attempts[key] = a
	return nil
}

// Attempts implements observation.Ledger.
func (m *Memory) Attempts(_ context.Context, dataset string) ([]observation.Attempt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []observation.Attempt{}
	for k, a := range m.attempts {
		if k.Dataset == dataset {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Key, out[j].Key
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Day < b.Day
	})
	return out, nil
}
