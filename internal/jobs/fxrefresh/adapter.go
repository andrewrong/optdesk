package fxrefresh

import (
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
