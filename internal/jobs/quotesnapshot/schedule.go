package quotesnapshot

import "github.com/andrewrong/optdesk/internal/runner"

// Rules is the one declaration of the job's rules: the slot of the manifest, the run bound (0 when the table gives
// none), whether a restart between the slot start and the window close must be avoided, the window of the keys
// ([window] of the manifest; the rule is carried, not applied), and the repeat: the distance of two starts and the
// span from the first slot to the last, the greatest step that lands on every slot, so the scheduler starts the job
// at each slot instant.
func (j *job) Rules() runner.JobRules {
	cal, anchor, zone, offset := j.m.sched.Schedule()
	every, span := j.m.repeat()
	return runner.JobRules{Scheduled: true, Calendar: cal, Anchor: anchor, Zone: zone, Offset: offset,
		Window: &runner.WindowRule{CalendarID: j.cal, OpenOffset: j.open, CloseOffset: j.close},
		Every:  every, Span: span, RunBound: j.m.sched.RunBound(), RestartSensitive: j.m.sched.RestartSensitive()}
}
