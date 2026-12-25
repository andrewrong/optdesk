package main

import (
	"context"

	"github.com/andrewrong/optdesk/internal/jobs"
	"github.com/andrewrong/optdesk/internal/store/completeness"
	"github.com/andrewrong/optdesk/internal/store/presence"
)

// Design: R-optdesk-238. The bars of a watch entry are stored under the name of its instrument (AAPL, 4063), while the
// contract of obs.price_bar names its key by the issuer (cik:..., edinet:...). The stored rows never carry the issuer
// name, so such a key stayed a gap for ever: the catch-up and the history recovery asked for its day again and again,
// and the keys that were present (index:, stock:) were never touched. issuerAliasStore reads the rows of an instrument
// as the rows of its issuer key as well.

// issuerAliasStore is an observationSource whose View of obs.price_bar also answers for the issuer key of an entry.
type issuerAliasStore struct {
	observationSource
	bySymbol map[string]string // instrument name -> issuer key
	byIssuer map[string]string // issuer key -> instrument name
}

// withIssuerAliases wraps src for the entries of watch that have an issuer and a symbol; with none it returns src.
func withIssuerAliases(src observationSource, watch []jobs.WatchEntry) observationSource {
	if src == nil {
		return nil
	}
	a := &issuerAliasStore{observationSource: src, bySymbol: map[string]string{}, byIssuer: map[string]string{}}
	for _, e := range watch {
		if e.Issuer == "" || e.Contract.Symbol == "" {
			continue
		}
		a.bySymbol[e.Contract.Symbol] = e.Issuer
		a.byIssuer[e.Issuer] = e.Contract.Symbol
	}
	if len(a.bySymbol) == 0 {
		return src
	}
	return a
}

// View implements observation.Store.
func (a *issuerAliasStore) View(ctx context.Context, dataset, subject string, from, to completeness.ObservationDay) ([]completeness.Stored, error) {
	if dataset != barsDatasetID && dataset != presence.PriceBarCloses {
		return a.observationSource.View(ctx, dataset, subject, from, to)
	}
	if sym, ok := a.byIssuer[subject]; ok {
		rows, err := a.observationSource.View(ctx, dataset, sym, from, to)
		for i := range rows {
			rows[i].Key.Subject = subject
		}
		return rows, err
	}
	rows, err := a.observationSource.View(ctx, dataset, subject, from, to)
	if err != nil || subject != "" {
		return rows, err
	}
	n := len(rows)
	for i := range n {
		if issuer, ok := a.bySymbol[rows[i].Key.Subject]; ok {
			dup := rows[i]
			dup.Key.Subject = issuer
			rows = append(rows, dup)
		}
	}
	return rows, nil
}
