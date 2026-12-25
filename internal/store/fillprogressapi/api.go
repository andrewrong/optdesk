// Package fillprogressapi declares the fill progress of a subject and its store: one row per (dataset, subject) saying
// up to which day the data is complete (docs/contracts/store/fillprogress.md). It holds declarations only, so that
// the store implementation and the callers of the rules (internal/store/fillprogress) share the types.
package fillprogressapi

import (
	"context"
	"time"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// Progress is one row of ops.fill_progress. An empty day and a zero time are unset. A row with only DatasetID and
// SubjectKey set is a subject without progress.
type Progress struct {
	DatasetID  string
	SubjectKey string
	// StartDay is the first day with data; empty until data has arrived.
	StartDay contracts.Day
	// DoneThrough is the last expected day up to which nothing is left to fill.
	DoneThrough contracts.Day
	// GapFrom is the first expected day after DoneThrough that has no value.
	GapFrom contracts.Day
	// EmptyTries counts the days on which the source answered and GapFrom stayed without a value; EmptyDay is the
	// latest of those days. EmptyThrough is the last day of the run of EmptyRuns that holds GapFrom. The three repeat
	// that run; a row stored without EmptyRuns has only them, and they give its run.
	EmptyTries   int
	EmptyDay     contracts.Day
	EmptyThrough contracts.Day
	// EmptyRuns are the empty answers of the days after DoneThrough, for every gap, ascending and not overlapping.
	EmptyRuns []EmptyRun
	// Skipped are the expected days the source confirmed it does not have, ascending.
	Skipped []contracts.Day
	// TriedThrough is the last day a failed request asked for (or the day before new days that failed alone): the
	// backoff (NextTryAt, FailCount) holds the days up to it. NextTryAt and FailCount belong to the gap at GapFrom.
	TriedThrough contracts.Day
	LastTryAt    time.Time
	NextTryAt    time.Time
	FailCount    int
	// The days after TriedThrough up to NewTriedThrough failed on their own, apart from the gap: they have their
	// own backoff (NewNextTryAt, NewFailCount).
	NewTriedThrough contracts.Day
	NewNextTryAt    time.Time
	NewFailCount    int
	LastError       string
	UpdatedAt       time.Time
}

// EmptyRun is the record of the days From to Through (both included), which the source answered without a value.
type EmptyRun struct {
	From    contracts.Day
	Through contracts.Day
	// Tries counts the UTC days with such an answer, Day is the latest of them and At the time of the latest answer.
	Tries int
	Day   contracts.Day
	At    time.Time
}

// Range is a run of consecutive expected days to request, both ends included.
type Range struct {
	From contracts.Day
	To   contracts.Day
}

// Store reads and writes the progress rows.
type Store interface {
	// List returns the rows of one dataset, ordered by subject key. No rows gives an empty non-nil slice.
	List(ctx context.Context, datasetID string) ([]Progress, error)
	// Put inserts or replaces the rows by (DatasetID, SubjectKey), all or nothing.
	Put(ctx context.Context, rows []Progress) error
	Close() error
}
