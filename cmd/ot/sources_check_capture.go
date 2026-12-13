package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
	"github.com/andrewrong/optdesk/internal/store/seriesdef"
)

// Design: docs/design/sources-check.md.

// checkCapture is what `ot sources check` puts between the production jobs and the stores: reads go to the open
// store, every write is kept in memory and never reaches it. The jobs are built by the production wiring over these
// wrappers, so the check asks the sources in the order of the source order file and with the identifiers of the table.
type checkCapture struct {
	mu     sync.Mutex
	on     bool // the ids resolved while on are the instruments of the keys being run
	ids    map[int64]bool
	prices []contracts.PriceBar
	fx     []contracts.FxRate
	points []contracts.SeriesPoint
	bars   bar.BarStore      // the store under the bar wrapper, read for the stored rows
	series store.SeriesStore // the store under the series wrapper
}

func newCheckCapture() *checkCapture { return &checkCapture{ids: map[int64]bool{}} }

// record switches the recording of resolved instrument ids.
func (c *checkCapture) record(on bool) { c.mu.Lock(); c.on = on; c.mu.Unlock() }

func (c *checkCapture) seen(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.on {
		c.ids[id] = true
	}
}

// captureBars is the bar store whose writes stay in memory.
type captureBars struct {
	bar.BarStore
	c *checkCapture
}

func (c *checkCapture) barStore(s bar.BarStore) bar.BarStore {
	c.bars = s
	return captureBars{BarStore: s, c: c}
}

func (s captureBars) InsertPriceBars(_ context.Context, rows []contracts.PriceBar) (int, error) {
	s.c.addPrices(rows)
	return len(rows), nil
}

func (s captureBars) UpsertPriceBars(_ context.Context, rows []contracts.PriceBar, _ string) (bar.BarWriteCount, error) {
	s.c.addPrices(rows)
	return bar.BarWriteCount{Written: len(rows)}, nil
}

func (s captureBars) ReplacePriceBars(_ context.Context, rows []contracts.PriceBar, _ string) (bar.BarWriteCount, error) {
	s.c.addPrices(rows)
	return bar.BarWriteCount{Written: len(rows)}, nil
}

func (s captureBars) InsertFxRates(_ context.Context, rows []contracts.FxRate) (int, error) {
	s.c.addFx(rows)
	return len(rows), nil
}

func (s captureBars) UpsertFxRates(_ context.Context, rows []contracts.FxRate, _ string) (bar.FxWriteCount, error) {
	s.c.addFx(rows)
	return bar.FxWriteCount{Written: len(rows)}, nil
}

func (s captureBars) UpsertFxRatesIntraday(_ context.Context, rows []contracts.FxRate, _ string) (bar.FxWriteCount, error) {
	return bar.FxWriteCount{Written: len(rows)}, nil
}

func (c *checkCapture) addPrices(rows []contracts.PriceBar) {
	c.mu.Lock()
	c.prices = append(c.prices, rows...)
	c.mu.Unlock()
}

func (c *checkCapture) addFx(rows []contracts.FxRate) {
	c.mu.Lock()
	c.fx = append(c.fx, rows...)
	c.mu.Unlock()
}

// captureSeries is the series store whose writes stay in memory, the fill of the second source included.
type captureSeries struct {
	store.SeriesStore
	c *checkCapture
}

func (c *checkCapture) seriesStore(s store.SeriesStore) store.SeriesStore {
	if c == nil {
		return s
	}
	c.series = s
	return captureSeries{SeriesStore: s, c: c}
}

func (s captureSeries) InsertSeriesPoints(_ context.Context, rows []contracts.SeriesPoint) error {
	s.c.addPoints(rows)
	return nil
}

func (s captureSeries) FillSeriesPoints(_ context.Context, rows []contracts.SeriesPoint, _ string) (seriesdef.WriteCount, error) {
	s.c.addPoints(rows)
	return seriesdef.WriteCount{}, nil
}

func (c *checkCapture) addPoints(rows []contracts.SeriesPoint) {
	c.mu.Lock()
	c.points = append(c.points, rows...)
	c.mu.Unlock()
}

// readOnlyInstruments is the instrument store of the check: it finds the instrument a con id names and never creates
// one, never records a con id.
type readOnlyInstruments struct {
	store.InstrumentStore
	c *checkCapture
}

// byConID is the optional read of the instrument store (internal/store/instrument).
type byConID interface {
	InstrumentsByConID(ctx context.Context, conIDs []int64) (map[int64]int64, error)
}

func (c *checkCapture) instruments(s store.InstrumentStore) store.InstrumentStore {
	if c == nil {
		return s
	}
	return readOnlyInstruments{InstrumentStore: s, c: c}
}

var errCheckNoInstrument = errors.New("the identifier table has no instrument for it (sources check creates none)")

func (s readOnlyInstruments) ResolveInstrument(ctx context.Context, key store.Identifier, _ store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	rd, ok := s.InstrumentStore.(byConID)
	conID, err := strconv.ParseInt(key.Value, 10, 64)
	if !ok || key.Scheme != "ibkr_conid" || err != nil {
		return 0, fmt.Errorf("resolve %s %q: %w", key.Scheme, key.Value, errCheckNoInstrument)
	}
	ids, err := rd.InstrumentsByConID(ctx, []int64{conID})
	if err != nil {
		return 0, err
	}
	id, found := ids[conID]
	if !found {
		return 0, fmt.Errorf("resolve %s %q: %w", key.Scheme, key.Value, errCheckNoInstrument)
	}
	s.c.seen(id)
	return id, nil
}

// ConID reads the con id valid now; RecordConID answers the con id it was given as already recorded, so the check
// writes none (the production job records a con id it found at the broker).
func (s readOnlyInstruments) ConID(ctx context.Context, typ, name string) (int64, bool, error) {
	book, ok := s.InstrumentStore.(interface {
		ConID(ctx context.Context, typ, name string) (int64, bool, error)
	})
	if !ok {
		return 0, false, nil
	}
	return book.ConID(ctx, typ, name)
}

func (s readOnlyInstruments) RecordConID(_ context.Context, _ store.InstrumentSpec, conID int64) (int64, error) {
	return conID, nil
}

// SchemeIdentifier reads one scheme of the identifier table when the store keeps it.
func (s readOnlyInstruments) SchemeIdentifier(ctx context.Context, typ, name, scheme string) (string, bool, error) {
	book, ok := s.InstrumentStore.(interface {
		SchemeIdentifier(ctx context.Context, typ, name, scheme string) (string, bool, error)
	})
	if !ok {
		return "", false, nil
	}
	return book.SchemeIdentifier(ctx, typ, name, scheme)
}

func (s captureSeries) UpsertSeriesPoints(_ context.Context, rows []contracts.SeriesPoint, _ string) (seriesdef.WriteCount, error) {
	s.c.addPoints(rows)
	return seriesdef.WriteCount{Written: len(rows)}, nil
}
