package observationpg

import (
	"context"
	"fmt"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Presence is what decides whether a dataset has a usable row for a key and day: package presence, handed in by
// cmd/ot. The run ledger, the valid rows of the raw table and rd.observation_view_r1 never decide it.
type Presence interface {
	Registered(dataset string) bool
	View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error)
}

// WithPresence sets the presence source View reads and returns the store.
func (s *Store) WithPresence(p Presence) *Store {
	s.pres = p
	return s
}

// viewRegistered is the view of a dataset whose rows a job writes to a table of its own: the keys that have a usable
// row there (the Presence decides that, and names the source of the row), plus the source_absent rows of the raw
// table, which are evidence that the source has no value for a day and are not presence.
func (s *Store) viewRegistered(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	if s.pres == nil || !s.pres.Registered(dataset) {
		return nil, fmt.Errorf("observationpg: no presence source for %s", dataset)
	}
	out, err := s.pres.View(ctx, dataset, subject, from, to)
	if err != nil {
		return nil, err
	}
	raw, err := s.read(ctx, rawSQL, dataset, subject, from, to)
	if err != nil {
		return nil, err
	}
	have := make(map[completeness.Key]bool, len(out))
	for _, r := range out {
		have[r.Key] = true
	}
	for _, r := range raw {
		if r.Status == completeness.StatusSourceAbsent && !have[r.Key] {
			out = append(out, r)
		}
	}
	return out, nil
}
