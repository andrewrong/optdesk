package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/instrument"
)

// instrumentView is the instrument reader of the live refresh: the page role reads rd views only.
type instrumentView interface {
	store.InstrumentReader
	Close() error
}

// openInstrumentViewDefault binds instrument.OpenViewReader; on error it returns a nil interface.
func openInstrumentViewDefault(ctx context.Context, dsn string) (instrumentView, error) {
	r, err := instrument.OpenViewReader(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return r, nil
}
