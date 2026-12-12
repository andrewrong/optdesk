package main

import (
	"context"
	"fmt"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
	"github.com/andrewrong/optdesk/internal/runner/sched"
)

// slotCheckDays is how many days from the reference day the slot check walks: a week holds every weekday and
// the weekend shape of each calendar.
const slotCheckDays = 7

// checkSlotWindows fails when a restart-sensitive scheduled job starts at or after the end of its window, naming
// the job. The window end is the ticker's: the session close of the calendar of the job (or of its Window())
// plus the close offset of the Window(), plus 0 for a job without one. Such a job would show ot scheduler
// can-restart a window that is already over when it starts. A calendar that cannot answer is no verdict here.
func checkSlotWindows(ctx context.Context, cal clock.Calendar, js []contracts.Job, from time.Time) error {
	for _, j := range js {
		sj, ok := j.(runner.Scheduled)
		if !ok {
			continue
		}
		if rs, ok := j.(runner.RestartSensitive); !ok || !rs.RestartSensitive() {
			continue
		}
		if err := checkSlotWindow(ctx, cal, j, sj, from); err != nil {
			return err
		}
	}
	return nil
}

func checkSlotWindow(ctx context.Context, cal clock.Calendar, j contracts.Job, sj runner.Scheduled, from time.Time) error {
	calID, anchor, zone, offset := sj.Schedule()
	slot := runner.Slot{JobID: j.ID(), CalendarID: calID, Anchor: anchor, Zone: zone, Offset: offset}
	starts, err := sched.NextStarts(ctx, cal, []runner.Slot{slot}, from, slotCheckDays)
	if err != nil {
		return nil
	}
	winCal, closeOffset := calID, time.Duration(0)
	if w, ok := j.(runner.Windowed); ok {
		id, _, off := w.Window()
		if id != "" {
			winCal = id
		}
		closeOffset = off
	}
	for _, s := range starts {
		day := contracts.Day(s.At.UTC().Format(time.DateOnly))
		ses, err := cal.Session(ctx, winCal, day)
		if err != nil || !ses.IsSession {
			continue
		}
		if end := ses.CloseAt.Add(closeOffset); !end.After(s.At) {
			return fmt.Errorf("job %s starts at %s, not before the end of its window at %s", j.ID(),
				s.At.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339))
		}
	}
	return nil
}
