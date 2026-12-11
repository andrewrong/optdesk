package barsrefresh

import (
	"github.com/andrewrong/optdesk/internal/jobs"
)

const symPrefix = "sym:"

// IndexKey is the key bars_refresh plans for an [[index]] symbol.
func IndexKey(symbol string) string { return indexPrefix + symbol }

// StockKey is the key bars_refresh plans for a [[stock]] symbol.
func StockKey(symbol string) string { return stockPrefix + symbol }

// EntryKey is the key bars_refresh plans for a watch entry: its Issuer, or sym:<symbol> when it has none.
func EntryKey(e jobs.WatchEntry) string {
	if e.Issuer != "" {
		return e.Issuer
	}
	return symPrefix + e.Contract.Symbol
}

// KeyOf returns the function that maps the symbol of an underlying to the key bars_refresh plans its bars under,
// for the manifest of the job and entries: an [[index]] first, then a watch entry, then a [[stock]]; a symbol none
// of them has is keyed as an entry without an issuer. It is the one mapping New, Contracts and the readers of
// obs.price_bar (the inputs of compute_figures) share.
func KeyOf(entries []jobs.WatchEntry) (func(symbol string) string, error) {
	m, err := DefaultManifest()
	if err != nil {
		return nil, err
	}
	byKey := map[string]string{}
	for _, s := range m.Stocks {
		byKey[s.Symbol] = StockKey(s.Symbol)
	}
	for _, e := range entries {
		byKey[e.Contract.Symbol] = EntryKey(e)
	}
	for _, ix := range m.Indexes {
		byKey[ix.Symbol] = IndexKey(ix.Symbol)
	}
	return func(symbol string) string {
		if k, ok := byKey[symbol]; ok {
			return k
		}
		return symPrefix + symbol
	}, nil
}
