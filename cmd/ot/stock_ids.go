package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/pages/market_state_page"
	"github.com/andrewrong/optdesk/internal/store/instrument"
)

// extStockIDs is the key of the stock id reader deps in extDeps.
const extStockIDs = "stock_ids"

// openStockIDsFunc opens the stock id reader with the pages line.
type openStockIDsFunc func(ctx context.Context, dsn string) (stockIDStore, error)

// stockIDStore is the stock id reader with its Close.
type stockIDStore interface {
	market_state_page.StockIDReader
	Close() error
}

// stockIDDeps is the ext deps of the stock id reader: its opener. A nil opener leaves the reader nil, which the
// pages that read it show as the gap no_reader.
type stockIDDeps struct{ openStockIDs openStockIDsFunc }

func init() {
	extDeps[extStockIDs] = func() any { return stockIDDeps{openStockIDs: openStockIDsDefault} }
}

// openStockIDsDefault binds instrument.OpenStockIDs to openStockIDsFunc. On error it returns a nil interface, not
// a *instrument.StockIDs nil held in one.
func openStockIDsDefault(ctx context.Context, dsn string) (stockIDStore, error) {
	s, err := instrument.OpenStockIDs(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return s, nil
}

// stockIDOpener returns the opener of the stock id reader, or nil when the key is missing, holds another
// type or holds no opener. It never panics.
func stockIDOpener(a *app) openStockIDsFunc {
	d, ok := a.deps.ext[extStockIDs].(stockIDDeps)
	if !ok {
		return nil
	}
	return d.openStockIDs
}
