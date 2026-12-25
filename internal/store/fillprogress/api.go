// Package fillprogress holds the rules of incremental filling: from the progress of a subject, the expected days and
// the days that have a value it gives the new progress and the ranges to request. It is pure: it reads no database
// and no clock (docs/contracts/store/fillprogress.md).
package fillprogress

import "github.com/andrewrong/optdesk/internal/store/fillprogressapi"

// Progress is the progress of one (dataset, subject).
type Progress = fillprogressapi.Progress

// EmptyRun is the record of days the source answered without a value.
type EmptyRun = fillprogressapi.EmptyRun

// Range is a run of consecutive expected days to request.
type Range = fillprogressapi.Range

// Store reads and writes the progress rows.
type Store = fillprogressapi.Store
