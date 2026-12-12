package optioneod

import (
	"github.com/andrewrong/optdesk/internal/jobs/shared"
	"github.com/andrewrong/optdesk/internal/runner"
)

// Rules is the one declaration of the job's rules: the slot of the manifest, the run bound (0 when the table gives
// none), whether a restart between the slot start and the window close must be avoided, and the window of the keys
// ([window] of the manifest; the rule is carried, not applied).
func (j *job) Rules() runner.JobRules {
	cal, anchor, zone, offset := j.m.sched.Schedule()
	return runner.JobRules{Scheduled: true, Calendar: cal, Anchor: anchor, Zone: zone, Offset: offset,
		Window:   &runner.WindowRule{CalendarID: j.cal, OpenOffset: j.open, CloseOffset: j.close},
		RunBound: j.m.sched.RunBound(), RestartSensitive: j.m.sched.RestartSensitive()}
}

// The anchor names the manifest checks the slot against.
const (
	anchorOpen  = shared.AnchorOpen
	anchorClose = shared.AnchorClose
)
