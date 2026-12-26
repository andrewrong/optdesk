package main

import (
	"context"
	"sync"
	"time"

	"github.com/andrewrong/optdesk/internal/clock"
	"github.com/andrewrong/optdesk/internal/contracts"
	"github.com/andrewrong/optdesk/internal/runner"
)

// Design: docs/contracts/store/workitem.md: the windows the data health page judges an item without a record by. They
// are those of the option jobs in the ledger (work_options.go).

var windowRuleJobs = sync.OnceValues(buildOptionRuleJobs)

// pageWindows is the end of the window of an option job: stop_after of an open pull, the end of a slot of the quotes
// ("" the last one) and the session close of a close pull. cal may be nil: the regular close is taken then.
func pageWindows(cal clock.Calendar) func(context.Context, string, contracts.Day, string) (time.Time, bool) {
	return func(ctx context.Context, id string, day contracts.Day, subject string) (time.Time, bool) {
		of, ok := optionJobs[id]
		if !ok || of.kind == optionAux {
			return time.Time{}, false
		}
		// A failed constructor leaves its job out: the window then lasts the day.
		jobs, _ := windowRuleJobs()
		job := jobs[id]
		switch of.kind {
		case optionPull:
			if live, ok := job.(runner.Live); ok {
				return live.LiveUntil(string(day), subject)
			}
		case optionQuote:
			return slotEnd(ctx, job, day, subject)
		case optionClose:
			return closeOf(ctx, cal, runner.RulesOf(job).Calendar, day)
		}
		return time.Time{}, false
	}
}

// slotEnd is the end of the window of the slot, of the latest one of the day for "".
func slotEnd(ctx context.Context, job contracts.Job, day contracts.Day, slot string) (time.Time, bool) {
	w, ok := job.(interface {
		SlotWindow(day, slot string) (from, until time.Time, ok bool)
	})
	if !ok {
		return time.Time{}, false
	}
	slots := []string{slot}
	if slot == "" {
		keys, _, err := job.Plan(ctx, day)
		if err != nil {
			return time.Time{}, false
		}
		slots = slots[:0]
		for _, k := range keys {
			slots = append(slots, k.SubjectKey)
		}
	}
	var end time.Time
	for _, s := range slots {
		if _, until, ok := w.SlotWindow(string(day), s); ok && until.After(end) {
			end = until
		}
	}
	return end, !end.IsZero()
}

// closeOf is the close of the session of day: the stored one, else that of a regular day of the calendar.
func closeOf(ctx context.Context, cal clock.Calendar, calendar string, day contracts.Day) (time.Time, bool) {
	if cal != nil {
		if s, err := cal.Session(ctx, calendar, day); err == nil && s.IsSession {
			return s.CloseAt, true
		}
	}
	h, ok := regularHours[calendar]
	if !ok {
		return time.Time{}, false
	}
	zone, err := time.LoadLocation(h.zone)
	if err != nil {
		return time.Time{}, false
	}
	end, err := time.ParseInLocation(time.DateOnly+" 1504", string(day)+" "+h.close, zone)
	return end, err == nil
}
