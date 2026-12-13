package fxrefresh

import (
	"context"

	"github.com/andrewrong/optdesk/internal/broker"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/fxpairs"
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/sources"
)

// WithAdapter replaces the adapter of the primary (ibkr_midpoint) step of a job New built and reports true; any
// other job is left alone (false).
func WithAdapter(j contracts.Job, a sources.Adapter) bool {
	jb, ok := j.(*job)
	if !ok || a == nil {
		return false
	}
	jb.primary = a
	return true
}

// lookup is the identifier row of a pair: its contract fields, with the con id the job holds for it.
func (j *job) lookup(kind sources.SeriesKind, key string) (shared.Identifier, bool) {
	p, ok := j.identPair(kind, key)
	if !ok {
		return shared.Identifier{}, false
	}
	id := shared.Identifier{SecType: p.SecType, Symbol: p.Symbol, Exchange: p.Exchange, Currency: p.Currency}
	j.mu.Lock()
	id.ConID = j.conIDs[key]
	j.mu.Unlock()
	return id, true
}

// ensureConID gives the pair its con_id from master.instrument_identifier, else from one broker lookup written back
// there. A job with no book leaves the lookup to the adapter.
func (j *job) ensureConID(ctx context.Context, p fxpairs.Pair) contracts.TypedError {
	if j.book == nil {
		return nil
	}
	j.mu.Lock()
	_, ok := j.conIDs[p.Pair]
	j.mu.Unlock()
	if ok {
		return nil
	}
	c, terr := pairContract(ctx, j.book, j.b, p)
	if terr != nil {
		return terr
	}
	j.mu.Lock()
	j.conIDs[p.Pair] = c.ConID
	j.mu.Unlock()
	return nil
}

// recheckConID is the weekly con_id recheck of a pair: once per ISO week the broker is asked for the contract and a
// different answer is warned about and written to the book. A failure is logged; the run goes on with the stored id.
func (j *job) recheckConID(ctx context.Context, p fxpairs.Pair, day contracts.Day) {
	if j.book == nil || !j.weekly.Due(p.Pair, day) {
		return
	}
	c := broker.Contract{SecType: p.SecType, Symbol: p.Symbol, Exchange: p.Exchange, Currency: p.Currency}
	if err := shared.RecheckConID(ctx, j.log, j.book, j.b, pairSpec(p), c); err != nil {
		j.log.Warn("con_id recheck failed", "pair", p.Pair, "err", err)
	}
}

// identPair is the listed pair of a key.
func (j *job) identPair(kind sources.SeriesKind, key string) (fxpairs.Pair, bool) {
	if kind != sources.KindFX {
		return fxpairs.Pair{}, false
	}
	for _, p := range j.pairs {
		if p.Pair == key {
			return p, true
		}
	}
	return fxpairs.Pair{}, false
}
