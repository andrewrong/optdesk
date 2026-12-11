package main

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/jobs/barsrefresh"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/bar"
)

// xspWorld is an in-memory master.instrument plus obs.price_bar: the resolver records every instrument by its
// type and name, the way the store does, and the bar store keeps the rows by instrument id.
type xspWorld struct {
	broker.Broker
	mu    sync.Mutex
	conID map[string]int64
	insts []store.InstrumentName
	bars  []contracts.PriceBar
}

func (w *xspWorld) ResolveContract(_ context.Context, c broker.Contract) (broker.Resolved, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conID == nil {
		w.conID = map[string]int64{}
	}
	if w.conID[c.Symbol] == 0 {
		w.conID[c.Symbol] = int64(9000 + len(w.conID))
	}
	c.ConID = w.conID[c.Symbol]
	return broker.Resolved{Listed: true, Contract: c}, nil
}

func (w *xspWorld) ResolveInstrument(_ context.Context, k store.Identifier, s store.InstrumentSpec, _ []store.Identifier) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	id, err := strconv.ParseInt(k.Value, 10, 64)
	if err != nil {
		return 0, err
	}
	for _, i := range w.insts {
		if i.InstrumentID == id {
			return id, nil
		}
	}
	w.insts = append(w.insts, store.InstrumentName{InstrumentID: id, Type: s.Type, Name: s.Name})
	return id, nil
}

func (w *xspWorld) IndexIDs(_ context.Context, names []string) ([]store.InstrumentName, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []store.InstrumentName
	for _, i := range w.insts {
		for _, n := range names {
			if i.Type == "index" && i.Name == n {
				out = append(out, i)
			}
		}
	}
	return out, nil
}

func (w *xspWorld) InsertPriceBars(context.Context, []contracts.PriceBar) (int, error) { return 0, nil }

func (w *xspWorld) UpsertPriceBars(_ context.Context, rows []contracts.PriceBar, _ string) (bar.BarWriteCount, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.bars = append(w.bars, rows...)
	return bar.BarWriteCount{Written: len(rows)}, nil
}

func (w *xspWorld) PriceBars(_ context.Context, id int64, basis string, _, _ contracts.Day) ([]contracts.PriceBar, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []contracts.PriceBar
	for _, b := range w.bars {
		if int64(b.InstrumentID) == id && string(b.Basis) == basis {
			out = append(out, b)
		}
	}
	return out, nil
}

type xspHistory struct{}

func (xspHistory) Bars(_ context.Context, q broker.BarQuery) ([]broker.Bar, error) {
	if q.Contract.Symbol == "XSP" {
		return []broker.Bar{{Day: "2026-12-10", Open: "60", High: "61", Low: "59", Close: "60.5"}}, nil
	}
	return []broker.Bar{{Day: "2026-12-10", Open: "6000", High: "6100", Low: "5900", Close: "6050"}}, nil
}
func (xspHistory) Close() error { return nil }

// covers: A2
func TestXspBarsReadByComputeFigures(t *testing.T) {
	t.Parallel()
	w := &xspWorld{}
	now := fakeClock{time.Date(2026, 12, 10, 22, 0, 0, 0, time.UTC)}
	j, err := barsrefresh.New(w, xspHistory{}, w, w, w, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	keys := []contracts.ExpectedKey{{DatasetID: "obs.price_bar", SubjectKey: "index:XSP"}}
	if res := j.Run(context.Background(), "2026-12-10", keys); res.Err != nil {
		t.Fatal(res.Err)
	}
	// the reader option_eod_index and compute_figures use: index ids by the chain's underlying name, then trades bars
	closes, err := indexCloses{bars: w, ids: w}.IndexCloses(context.Background(), "XSP", "2026-12-01", "2026-12-10")
	if err != nil {
		t.Fatal(err)
	}
	if len(closes) != 1 || closes[0] != "60.5" {
		t.Fatalf("XSP closes %v, want [60.5]", closes)
	}
}
