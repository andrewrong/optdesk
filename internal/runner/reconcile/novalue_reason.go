package reconcile

import "errors"

// reasonedError is a job error that names the reason of the run it ends.
type reasonedError interface {
	error
	ReasonCode() string
}

// noValueReason is the reason of a run that ended with the no_value error err: the one err names (a job that skipped
// the key for a reason of its own, such as a slot window that has passed), else current.
func noValueReason(err error, current string) string {
	if r, ok := errors.AsType[reasonedError](err); ok && r.ReasonCode() != "" {
		return r.ReasonCode()
	}
	return current
}
