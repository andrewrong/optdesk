package quotesnapshot

import "github.com/andrewrong/optdesk/internal/runner"

// Rules is the one declaration of the job's rules: the slot of the manifest, the run bound (0 when the table gives
// none), whether a restart between the slot start and the window close must be avoided, the window of the keys
// ([window] of the manifest; the rule is carried, not applied), and the repeat: the distance of two starts and the
// span from the first slot to the last, the greatest step that lands on every slot, so the scheduler starts the job
// at each slot instant.
func (j *job) Rules() runner.JobRules {
	r := j.m.sched.Rules()
	r.Window = &runner.WindowRule{CalendarID: j.cal, OpenOffset: j.open, CloseOffset: j.close}
	r.Every, r.Span = j.m.repeat()
	return r
}
