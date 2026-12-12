package optioneod

import (
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
)

// Rules is the one declaration of the job's rules: the slot of the manifest, the run bound (0 when the table gives
// none), whether a restart between the slot start and the window close must be avoided, and the window of the keys
// ([window] of the manifest; the rule is carried, not applied).
func (j *job) Rules() runner.JobRules {
	r := j.m.sched.Rules()
	r.Window = &runner.WindowRule{CalendarID: j.cal, OpenOffset: j.open, CloseOffset: j.close}
	return r
}

// The anchor names the manifest checks the slot against.
const (
	anchorOpen  = shared.AnchorOpen
	anchorClose = shared.AnchorClose
)
