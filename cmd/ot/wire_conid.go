package main

import (
	"context"
	"errors"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// intradayWithConIDs is the intraday upserter that also keeps the con ids of master.instrument_identifier, so the
// fx_intraday job reads the con_id of a pair there (the job asks its writer for shared.ConIDBook).
type intradayWithConIDs struct {
	bar.FxRateIntradayUpserter
	shared.ConIDBook
}

// withConIDs adds the con ids of the instrument store to the intraday writer; a store that keeps none leaves it alone.
func withConIDs(w bar.FxRateIntradayUpserter, inst store.InstrumentStore) bar.FxRateIntradayUpserter {
	book, ok := inst.(shared.ConIDBook)
	if !ok {
		return w
	}
	return intradayWithConIDs{w, book}
}

// barsWithConIDs is the bar store that also keeps the con ids, for the fx_refresh job.
type barsWithConIDs struct {
	bar.BarStore
	shared.ConIDBook
	schemes shared.SchemeBook // the identifier table; nil when the instrument store keeps none
}

// SchemeIdentifier reads one scheme of master.instrument_identifier; with no table it finds nothing.
func (b barsWithConIDs) SchemeIdentifier(ctx context.Context, typ, name, scheme string) (string, bool, error) {
	if b.schemes == nil {
		return "", false, nil
	}
	return b.schemes.SchemeIdentifier(ctx, typ, name, scheme)
}

var errNoFxUpsert = errors.New("the bar store has no fx upsert")

// UpsertFxRates forwards to the bar store; the job finds its upserter through the writer it was given.
func (b barsWithConIDs) UpsertFxRates(ctx context.Context, rows []contracts.FxRate, writtenBy string) (bar.FxWriteCount, error) {
	u, ok := b.BarStore.(bar.FxRateUpserter)
	if !ok {
		return bar.FxWriteCount{}, errNoFxUpsert
	}
	return u.UpsertFxRates(ctx, rows, writtenBy)
}

// barsConIDs adds the con ids of the instrument store to the bar store; a store that keeps none leaves it alone.
func barsConIDs(bars bar.BarStore, inst store.InstrumentStore) bar.BarStore {
	book, ok := inst.(shared.ConIDBook)
	if !ok {
		return bars
	}
	schemes, _ := inst.(shared.SchemeBook)
	return barsWithConIDs{BarStore: bars, ConIDBook: book, schemes: schemes}
}
