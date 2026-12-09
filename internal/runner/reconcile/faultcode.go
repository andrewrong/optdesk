package reconcile

import (
	"errors"

	"github.com/andrewrong/optdesk/internal/contracts"
)

// FaultCode is the error code of a run that failed for a reason that is no confirmed data fact: a bug, a bad
// wiring, a validation that refused the key, an untyped or canceled call. A fault is not a verdict about the data:
// catch-up retries it at the slow permanent interval and a manual backfill accepts it, so a deployed fix takes
// effect without a hand edit.
const FaultCode = "fault"

// dataFact is implemented, with a true answer, by an error that records a confirmed data fact: the source answered
// that the instrument or series is not listed, not served or not supported. This is the one whitelist of
// "permanent" verdicts; an error that does not implement it is a fault, so a new error defaults to fault.
type dataFact interface{ DataFact() bool }

// errorCodeOf is the error code a run stores for a job error: permanent only for a data fact, FaultCode for every
// other permanent error, the kind itself for the rest.
func errorCodeOf(err contracts.TypedError) string {
	if err.Kind() != contracts.Permanent {
		return string(err.Kind())
	}
	var f dataFact
	if errors.As(err, &f) && f.DataFact() {
		return string(contracts.Permanent)
	}
	return FaultCode
}
