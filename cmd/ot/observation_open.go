package main

import (
	"context"
	"errors"

	"github.com/andrewrong/optdesk/internal/store/observationpg"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// observationStore is the observation store with its presence source: View answers from the tables the jobs write
// (package presence), never from the run ledger or the raw table's valid rows.
type observationStore struct {
	*observationpg.Store
	pres *presence.Reader
}

// openObservation opens the observation store and the presence reader on dsn, the one place they are put together.
func openObservation(ctx context.Context, dsn string) (*observationStore, error) {
	st, err := observationpg.Open(ctx, dsn)
	if err != nil {
		return nil, err
	}
	pr, err := presence.Open(ctx, dsn)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	return &observationStore{Store: st.WithPresence(pr), pres: pr}, nil
}

// Close releases both connections.
func (o *observationStore) Close() error {
	return errors.Join(o.Store.Close(), o.pres.Close())
}
