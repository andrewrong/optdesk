// Package candidaterange declares the read of the candidate rows of some underlyings over a range of days, so a
// caller that needs a few underlyings does not read every day's whole table. It holds declarations only; the
// implementations are internal/store/candidate (the old table) and internal/store/strategyresultpg (the results,
// and the two combined). The rules of which rows count are those of store.CandidateReader.Candidates.
package candidaterange

import (
	"context"

	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/store"
	"github.com/andrewrong/optdesk/internal/store/strategyresult"
)

// Reader reads the candidate rows of some underlyings.
type Reader interface {
	// UnderlyingIDs returns every instrument, of any type and status, whose name is in names, ordered by
	// InstrumentID; a name held by several instruments gives each. No names gives none and reads nothing.
	UnderlyingIDs(ctx context.Context, names []string) ([]store.InstrumentName, error)
	// CandidatesRange returns, for each day of from to to (both included) and each kind of kinds, the rows of the
	// underlyings that store.CandidateReader.Candidates(day, kind) returns: the newest run is that of the whole day
	// and kind, so a run without the underlyings gives none of them. The rows are ordered by day, newest first,
	// then by kind in the order of kinds, then as Candidates orders them. No underlyings gives none and reads
	// nothing.
	CandidatesRange(ctx context.Context, from, to contracts.Day, kinds []string,
		underlyings []int) ([]store.Candidate, error)
}

// ResultReader reads the strategy results of some underlyings.
type ResultReader interface {
	// ResultsRange returns days, the days of from to to (both included) that have a run of strategy, and the rows
	// of the underlyings written by the newest run of each of those days, in no particular order. The newest run
	// is that of strategyresult.Reader.Results.
	ResultsRange(ctx context.Context, from, to contracts.Day, strategy string,
		underlyings []int) (days []contracts.Day, rows []strategyresult.Row, err error)
}
