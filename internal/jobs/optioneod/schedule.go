package optioneod

import (
	"time"

	"github.com/andrewrong/optdesk/internal/jobs/shared"
)

// Schedule is the slot of the manifest as plain values; the scheduler turns it into start instants.
func (j *job) Schedule() (calendarID, anchor, zone string, offset time.Duration) {
	return j.m.sched.Schedule()
}

// RunBound is the longest time one run may take; 0 when the table gives none.
func (j *job) RunBound() time.Duration { return j.m.sched.RunBound() }

// RestartSensitive is true when a restart between the slot start and the window close must be avoided.
func (j *job) RestartSensitive() bool { return j.m.sched.RestartSensitive() }

// The anchor names the manifest checks the slot against.
const (
	anchorOpen  = shared.AnchorOpen
	anchorClose = shared.AnchorClose
)
