// Package gapview is the read side of the gaps for pages: it reads the stored observations of a dataset and answers
// with completeness.Gaps, the data date and the expected keys of a range. A page shows these and keeps no
// answer of its own; the ledger's marks are not read (docs/design/data-completeness.md, Decision 8).
package gapview

import (
	"context"

	"github.com/andrewrong/optdesk/internal/store/completeness"
)

// Result is what the store says about one dataset over [From, To].
type Result struct {
	From, To completeness.ObservationDay
	// Expected are the keys the contract expects in the range.
	Expected []completeness.Key
	// Gaps is completeness.Gaps of the contract at To, limited to the range.
	Gaps []completeness.Gap
	// DataDate is the newest observation day with a valid value in the range, "" when there is none.
	DataDate completeness.ObservationDay
}

// Reader answers the Result of a dataset. ok is false when no contract declares the dataset. The implementation
// is internal/store/gapviewstore.
type Reader interface {
	Dataset(ctx context.Context, dataset string, from, to completeness.ObservationDay) (Result, bool, error)
}
