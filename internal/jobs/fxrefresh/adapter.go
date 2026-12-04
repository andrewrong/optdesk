package fxrefresh

import (
	"context"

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

// pairIdentifiers is the identifier row of each listed pair at the primary source.
func pairIdentifiers(pairs []fxpairs.Pair) shared.IdentifierMap {
	ids := shared.IdentifierMap{}
	for _, p := range pairs {
		ids[shared.IdentifierKey{Kind: sources.KindFX, Key: p.Pair}] = shared.Identifier{
			SecType: p.SecType, Symbol: p.Symbol, Exchange: p.Exchange, Currency: p.Currency,
		}
	}
	return ids
}

// lookup is the identifier row of a pair: its contract fields, with the con id the job holds for it.
func (j *job) lookup(kind sources.SeriesKind, key string) (shared.Identifier, bool) {
	id, ok := pairIdentifiers(j.pairs).Lookup(kind, key)
	if !ok {
		return id, false
	}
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
