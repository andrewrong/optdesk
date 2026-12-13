package fredseries

import (
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/sourceorder"
)

// WithSourceOrder sets the source order of a job built by New and reports whether j was such a job: a series whose
// entry lists nyfed after fred gets the second source for a run day the primary gave no value. A job without one
// asks by sourceorder.Default.
func WithSourceOrder(j contracts.Job, c sourceorder.Config) bool {
	jb, ok := j.(*job)
	if !ok {
		return false
	}
	jb.order = c
	return true
}
